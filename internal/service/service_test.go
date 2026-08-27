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

func TestOfflineSweepReturnsRouteAuditFailure(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "offline-audit.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	reg := parser.NewRegistry()
	reg.Register(parser.TempSensorParser())
	reg.Register(parser.WaterMeterParser())
	svc := NewService(reg, st, filepath.Join(dir, "streams"), "", time.Minute)

	f := testFrame("temp_sensor_v1", "dev-offline-audit", 1, map[string]string{"temperature": "20"})
	if _, err := st.PersistFrame(f, "temp_sensor_v1", "Temperature Sensor v1", "fw", model.FrameStateProcessed, nil); err != nil {
		t.Fatalf("persist stale device: %v", err)
	}
	if err := st.UpdateDeviceState(f.DeviceID, model.DeviceStateNormal, 1000); err != nil {
		t.Fatalf("set stale last-active time: %v", err)
	}

	driverName := ""
	for _, name := range sql.Drivers() {
		if name == "sqlite" || name == "sqlite3" {
			driverName = name
			break
		}
	}
	if driverName == "" {
		t.Fatal("registered SQLite driver not found")
	}
	triggerDB, err := sql.Open(driverName, dbPath)
	if err != nil {
		t.Fatalf("open trigger connection: %v", err)
	}
	if _, err := triggerDB.Exec(`
		CREATE TRIGGER reject_offline_route_audit
		BEFORE INSERT ON event_route_logs
		BEGIN
			SELECT RAISE(FAIL, 'offline route audit rejected');
		END
	`); err != nil {
		triggerDB.Close()
		t.Fatalf("create route-log rejection trigger: %v", err)
	}
	if err := triggerDB.Close(); err != nil {
		t.Fatalf("close trigger connection: %v", err)
	}

	var routedRules []string
	sweeper := NewOfflineSweep(st, time.Minute, func(ev *model.Event) error {
		routedRules = append(routedRules, ev.RuleName)
		_, err := svc.RouteEvent(ev)
		return err
	})
	sweepErr := sweeper.RunOnce()

	if len(routedRules) != 1 || routedRules[0] != "offline_detected" {
		t.Errorf("routed rules = %v, want one offline_detected attempt", routedRules)
	}
	logs, err := st.CountRouteLogs()
	if err != nil {
		t.Fatalf("count route logs: %v", err)
	}
	if logs != 0 {
		t.Errorf("route logs = %d, want 0 after rejected insert", logs)
	}
	if sweepErr == nil {
		t.Error("offline sweep returned nil after route audit rejection")
	} else if !strings.Contains(sweepErr.Error(), "offline route audit rejected") {
		t.Errorf("offline sweep error = %q, want trigger rejection detail", sweepErr)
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
