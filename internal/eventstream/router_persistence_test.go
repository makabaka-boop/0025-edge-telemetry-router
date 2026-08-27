package eventstream

import (
	"strings"
	"testing"

	"edgetelemetry/internal/model"
	"edgetelemetry/internal/store"
)

type closedStoreStdoutRecorder struct {
	events []model.Event
}

func (s *closedStoreStdoutRecorder) Name() string {
	return "stdout_stream"
}

func (s *closedStoreStdoutRecorder) Write(ev model.Event) error {
	s.events = append(s.events, ev)
	return nil
}

func TestRouteWarningReturnsClosedStoreErrorAfterStreamWrite(t *testing.T) {
	dbPath := t.TempDir() + "/events.db"
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}

	ev := &model.Event{
		DeviceID:     "device-warning",
		RuleName:     "warning-rule",
		RuleType:     model.RuleTypeThreshold,
		Severity:     model.SeverityWarning,
		HitValue:     "81",
		OccurredAtMS: 1234,
		Status:       model.EventStateCreated,
	}
	eventID, err := st.InsertEvent(ev)
	if err != nil {
		st.Close()
		t.Fatalf("insert event: %v", err)
	}

	router := NewRouter(t.TempDir(), "", st)
	stdout := &closedStoreStdoutRecorder{}
	router.streams["stdout_stream"] = stdout

	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	routeErr := router.Route(ev, eventID)
	if len(stdout.events) != 1 {
		t.Errorf("stdout stream writes = %d, want 1", len(stdout.events))
	} else {
		got := stdout.events[0]
		if got.DeviceID != ev.DeviceID || got.Severity != model.SeverityWarning {
			t.Errorf("stdout stream event = device %q severity %q, want device %q severity %q", got.DeviceID, got.Severity, ev.DeviceID, model.SeverityWarning)
		}
	}
	if ev.RoutedStream != "stdout_stream" {
		t.Errorf("routed stream = %q, want stdout_stream", ev.RoutedStream)
	}

	checkStore, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer checkStore.Close()
	logCount, err := checkStore.CountRouteLogs()
	if err != nil {
		t.Fatalf("count route logs: %v", err)
	}
	if logCount != 0 {
		t.Errorf("route logs = %d, want 0 after closed-store persistence failure", logCount)
	}

	if routeErr == nil {
		t.Fatal("Route returned nil after the store was closed")
	}
	if !strings.Contains(strings.ToLower(routeErr.Error()), "database is closed") {
		t.Fatalf("Route error = %q, want closed database persistence error", routeErr)
	}
}
