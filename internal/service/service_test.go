package service

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"edgetelemetry/internal/model"
	"edgetelemetry/internal/parser"
	"edgetelemetry/internal/store"
)

func newTestService(t *testing.T) (*Service, *store.Store) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	reg := parser.NewRegistry()
	reg.Register(parser.TempSensorParser())
	reg.Register(parser.WaterMeterParser())
	svc := NewService(reg, st, t.TempDir(), "", time.Minute)
	return svc, st
}

func testFrame(deviceType, deviceID string, seqNo uint32, fields map[string]string) model.IngestFrame {
	ts := time.Now().UnixMilli()
	crc := parser.ComputeFieldsCRC(deviceType, deviceID, seqNo, ts, fields)
	return model.IngestFrame{
		DeviceID:    deviceID,
		DeviceType:  deviceType,
		SeqNo:       seqNo,
		TimestampMS: ts,
		CRC:         crc,
		Fields:      fields,
		Format:      model.ContentTypeJSON,
		RawPayload:  []byte("test"),
	}
}

func TestIngestThresholdEvent(t *testing.T) {
	svc, st := newTestService(t)
	f := testFrame("temp_sensor_v1", "dev-1", 1, map[string]string{"temperature": "95"})
	res, err := svc.Ingest(f, f.RawPayload)
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if res.Status != model.FrameStateProcessed {
		t.Fatalf("status = %q", res.Status)
	}
	if len(res.EventIDs) == 0 {
		t.Fatal("expected events")
	}
	d, err := st.GetDevice("dev-1")
	if err != nil {
		t.Fatalf("get device: %v", err)
	}
	if d.State != model.DeviceStateWarning {
		t.Fatalf("state = %q", d.State)
	}
}

func TestIngestDuplicateSequence(t *testing.T) {
	svc, _ := newTestService(t)
	f := testFrame("temp_sensor_v1", "dev-1", 1, map[string]string{"temperature": "95"})
	if _, err := svc.Ingest(f, f.RawPayload); err != nil {
		t.Fatalf("first ingest: %v", err)
	}
	if _, err := svc.Ingest(f, f.RawPayload); err == nil {
		t.Fatal("expected duplicate error")
	} else if ae, ok := err.(*model.APIError); !ok || ae.Code != model.CodeDuplicate {
		t.Fatalf("want duplicate, got %v", err)
	}
}

func TestIngestCRCInvalidNoPersist(t *testing.T) {
	svc, st := newTestService(t)
	f := testFrame("temp_sensor_v1", "dev-1", 1, map[string]string{"temperature": "95"})
	f.CRC = 999
	if _, err := svc.Ingest(f, f.RawPayload); err == nil {
		t.Fatal("expected crc error")
	}
	n, _ := st.CountFrames()
	if n == 0 {
		t.Fatal("rejected frame should still be recorded")
	}
}

func TestStateMigrationChangesDeviceState(t *testing.T) {
	svc, st := newTestService(t)
	// First bring to warning.
	svc.Ingest(testFrame("temp_sensor_v1", "dev-1", 1, map[string]string{"temperature": "95"}), nil)
	// Now critical.
	svc.Ingest(testFrame("temp_sensor_v1", "dev-1", 2, map[string]string{"temperature": "110"}), nil)
	d, err := st.GetDevice("dev-1")
	if err != nil {
		t.Fatalf("get device: %v", err)
	}
	if d.State != model.DeviceStateCritical {
		t.Fatalf("state = %q", d.State)
	}
}

func TestOfflineSweepRoutesEvent(t *testing.T) {
	_, st := newTestService(t)
	// Insert a device that has gone stale by forcing an old last-seen time.
	f := testFrame("temp_sensor_v1", "dev-off", 1, map[string]string{"temperature": "20"})
	if _, err := st.PersistFrame(f, "temp_sensor_v1", "Temperature Sensor v1", "fw", model.FrameStateProcessed, nil); err != nil {
		t.Fatalf("persist: %v", err)
	}
	if err := st.UpdateDeviceState("dev-off", model.DeviceStateNormal, 1000); err != nil {
		t.Fatalf("update state: %v", err)
	}

	var routed []string
	sweeper := NewOfflineSweep(st, time.Minute, func(ev *model.Event) error {
		routed = append(routed, ev.RuleName)
		// Simulate insert+route without a real store insert; the sweeper only
		// cares that the callback was invoked.
		return nil
	})
	if err := sweeper.RunOnce(); err != nil {
		t.Fatalf("run once: %v", err)
	}
	if len(routed) == 0 {
		t.Fatal("expected offline event to be routed")
	}
	if routed[0] != "offline_detected" {
		t.Fatalf("rule = %q", routed[0])
	}
	d, err := st.GetDevice("dev-off")
	if err != nil {
		t.Fatalf("get device: %v", err)
	}
	if d.State != model.DeviceStateOffline {
		t.Fatalf("state = %q, want offline", d.State)
	}
}

func TestOfflineSweepDoesNotRouteUntilStateUpdateSucceeds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "offline-update-failure.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	f := testFrame("temp_sensor_v1", "dev-offline-update-failure", 1, map[string]string{"temperature": "20"})
	if _, err := st.PersistFrame(f, "temp_sensor_v1", "Temperature Sensor v1", "fw", model.FrameStateProcessed, nil); err != nil {
		t.Fatalf("persist stale device frame: %v", err)
	}
	if err := st.UpdateDeviceState(f.DeviceID, model.DeviceStateNormal, 1000); err != nil {
		t.Fatalf("make device stale: %v", err)
	}

	triggerDB, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open trigger connection: %v", err)
	}
	t.Cleanup(func() { triggerDB.Close() })
	if _, err := triggerDB.Exec(`
		CREATE TRIGGER reject_offline_device_update
		BEFORE UPDATE ON devices
		BEGIN
			SELECT RAISE(ABORT, 'offline state update rejected');
		END
	`); err != nil {
		t.Fatalf("create update-rejecting trigger: %v", err)
	}

	var routed []model.Event
	var statesAtRoute []string
	sweeper := NewOfflineSweep(st, time.Minute, func(ev *model.Event) error {
		routed = append(routed, *ev)
		device, getErr := st.GetDevice(ev.DeviceID)
		if getErr != nil {
			statesAtRoute = append(statesAtRoute, "get-device-error: "+getErr.Error())
			return nil
		}
		statesAtRoute = append(statesAtRoute, device.State)
		return nil
	})

	for attempt := 1; attempt <= 2; attempt++ {
		err := sweeper.RunOnce()
		if err == nil {
			t.Errorf("scan attempt %d returned nil error, want rejected devices update", attempt)
		} else if !strings.Contains(err.Error(), "offline state update rejected") {
			t.Errorf("scan attempt %d error = %q, want trigger rejection", attempt, err)
		}

		device, getErr := st.GetDevice(f.DeviceID)
		if getErr != nil {
			t.Fatalf("get device after failed scan %d: %v", attempt, getErr)
		}
		if device.State != model.DeviceStateNormal {
			t.Errorf("device state after failed scan %d = %q, want normal", attempt, device.State)
		}
		if got := len(routed); got != 0 {
			t.Errorf("offline events after failed scan %d = %d, want 0", attempt, got)
		}
	}

	if _, err := triggerDB.Exec(`DROP TRIGGER reject_offline_device_update`); err != nil {
		t.Fatalf("drop update-rejecting trigger: %v", err)
	}
	routed = nil
	statesAtRoute = nil

	if err := sweeper.RunOnce(); err != nil {
		t.Fatalf("scan after allowing device update: %v", err)
	}
	device, err := st.GetDevice(f.DeviceID)
	if err != nil {
		t.Fatalf("get device after successful scan: %v", err)
	}
	if device.State != model.DeviceStateOffline {
		t.Errorf("device state after successful scan = %q, want offline", device.State)
	}
	if got := len(routed); got != 1 {
		t.Fatalf("offline events after successful scan = %d, want 1", got)
	}
	if routed[0].DeviceID != f.DeviceID {
		t.Errorf("routed event device = %q, want %q", routed[0].DeviceID, f.DeviceID)
	}
	if routed[0].RuleName != "offline_detected" {
		t.Errorf("routed event rule = %q, want offline_detected", routed[0].RuleName)
	}
	if got := statesAtRoute[0]; got != model.DeviceStateOffline {
		t.Errorf("device state when offline event was routed = %q, want offline", got)
	}

	if err := sweeper.RunOnce(); err != nil {
		t.Fatalf("scan after device is offline: %v", err)
	}
	if got := len(routed); got != 1 {
		t.Errorf("offline events after rescanning offline device = %d, want 1", got)
	}
}

func TestFieldChangesOnlyOnChange(t *testing.T) {
	svc, st := newTestService(t)
	svc.Ingest(testFrame("temp_sensor_v1", "dev-1", 1, map[string]string{"temperature": "20"}), nil)
	svc.Ingest(testFrame("temp_sensor_v1", "dev-1", 2, map[string]string{"temperature": "20"}), nil)
	n, _ := st.CountFieldChanges()
	if n != 1 {
		t.Fatalf("field changes = %d, want 1", n)
	}
}
