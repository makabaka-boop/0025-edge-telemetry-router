package store

import (
	"path/filepath"
	"testing"

	"edgetelemetry/internal/model"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestOpenMigratesAndCreatesTables(t *testing.T) {
	s := newTestStore(t)
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('devices','ingest_frames','frame_field_changes','events','event_route_logs')`).Scan(&n); err != nil {
		t.Fatalf("query tables: %v", err)
	}
	if n != 5 {
		t.Fatalf("expected 5 tables, got %d", n)
	}
}

func TestPersistFrameAndUpsertDevice(t *testing.T) {
	s := newTestStore(t)
	f := model.IngestFrame{
		DeviceID:    "dev-1",
		DeviceType:  "temp_sensor_v1",
		SeqNo:       1,
		TimestampMS: 1700000000000,
		Format:      model.ContentTypeJSON,
		RawPayload:  []byte(`{"x":1}`),
		Fields:      map[string]string{"temperature": "25"},
	}
	changes := []model.FieldChange{
		{FieldName: "temperature", OldValue: "", NewValue: "25", Source: "ingest"},
	}
	id, err := s.PersistFrame(f, "temp_sensor_v1", "Temperature Sensor v1", "fw", model.FrameStateProcessed, changes)
	if err != nil {
		t.Fatalf("persist: %v", err)
	}
	if id <= 0 {
		t.Fatalf("bad frame id %d", id)
	}

	d, err := s.GetDevice("dev-1")
	if err != nil {
		t.Fatalf("get device: %v", err)
	}
	if d.DeviceType != "temp_sensor_v1" {
		t.Fatalf("device type = %q", d.DeviceType)
	}
	if d.LastFields["temperature"] != "25" {
		t.Fatalf("fields = %v", d.LastFields)
	}

	n, _ := s.CountFieldChanges()
	if n != 1 {
		t.Fatalf("field changes = %d", n)
	}
}

func TestPersistDuplicateSequence(t *testing.T) {
	s := newTestStore(t)
	f := model.IngestFrame{
		DeviceID:    "dev-1",
		DeviceType:  "temp_sensor_v1",
		SeqNo:       1,
		TimestampMS: 1700000000000,
		Format:      model.ContentTypeJSON,
		RawPayload:  []byte("x"),
		Fields:      map[string]string{"temperature": "25"},
	}
	if _, err := s.PersistFrame(f, "p", "n", "f", model.FrameStateProcessed, nil); err != nil {
		t.Fatalf("first persist: %v", err)
	}
	if _, err := s.PersistFrame(f, "p", "n", "f", model.FrameStateProcessed, nil); err != ErrDuplicateSequence {
		t.Fatalf("want ErrDuplicateSequence, got %v", err)
	}
}

func TestInsertAndQueryEvents(t *testing.T) {
	s := newTestStore(t)
	ev := &model.Event{
		DeviceID:     "dev-2",
		RuleName:     "high_temperature",
		RuleType:     model.RuleTypeThreshold,
		Severity:     model.SeverityWarning,
		HitValue:     "95",
		OccurredAtMS: 1700000000000,
		Status:       model.EventStateCreated,
	}
	id, err := s.InsertEvent(ev)
	if err != nil {
		t.Fatalf("insert event: %v", err)
	}
	if err := s.UpdateEventStatus(id, model.EventStateRouted, "stdout_stream"); err != nil {
		t.Fatalf("update status: %v", err)
	}
	page, err := s.QueryEvents(EventFilter{DeviceID: "dev-2"})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("page = %+v", page)
	}
	if page.Items[0].Status != model.EventStateRouted {
		t.Fatalf("status = %q", page.Items[0].Status)
	}
}

func TestQueryEventsSeverityFilter(t *testing.T) {
	s := newTestStore(t)
	_, _ = s.InsertEvent(&model.Event{DeviceID: "d", RuleName: "a", RuleType: model.RuleTypeThreshold, Severity: model.SeverityWarning, OccurredAtMS: 100, Status: model.EventStateCreated})
	_, _ = s.InsertEvent(&model.Event{DeviceID: "d", RuleName: "b", RuleType: model.RuleTypeThreshold, Severity: model.SeverityCritical, OccurredAtMS: 200, Status: model.EventStateCreated})
	page, err := s.QueryEvents(EventFilter{Severity: model.SeverityCritical})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if page.Total != 1 {
		t.Fatalf("total = %d", page.Total)
	}
}

func TestInsertRouteLog(t *testing.T) {
	s := newTestStore(t)
	ev := &model.Event{DeviceID: "d", RuleName: "r", RuleType: model.RuleTypeThreshold, Severity: model.SeverityInfo, OccurredAtMS: 1, Status: model.EventStateCreated}
	id, _ := s.InsertEvent(ev)
	_, _ = s.InsertEvent(&model.Event{DeviceID: "d", RuleName: "r2", RuleType: model.RuleTypeThreshold, Severity: model.SeverityInfo, OccurredAtMS: 2, Status: model.EventStateCreated})
	if err := s.InsertRouteLog(&model.RouteLog{EventID: id, StreamName: "stdout_stream", Severity: model.SeverityInfo, RoutedAtMS: 3, Success: true}); err != nil {
		t.Fatalf("insert route log: %v", err)
	}
	n, _ := s.CountRouteLogs()
	if n != 1 {
		t.Fatalf("route logs = %d", n)
	}
}

func TestListStaleDevices(t *testing.T) {
	s := newTestStore(t)
	f := model.IngestFrame{DeviceID: "dev-3", DeviceType: "temp_sensor_v1", SeqNo: 1, TimestampMS: 1000, Format: model.ContentTypeJSON, RawPayload: []byte("x"), Fields: map[string]string{"temperature": "20"}}
	s.PersistFrame(f, "p", "n", "f", model.FrameStateProcessed, nil)

	// Force an old last-seen timestamp to simulate a device that stopped reporting.
	if err := s.UpdateDeviceState("dev-3", model.DeviceStateNormal, 1000); err != nil {
		t.Fatalf("update state: %v", err)
	}

	stale, err := s.ListStaleDevices(NowMS())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(stale) == 0 {
		t.Fatal("expected stale device")
	}
}
