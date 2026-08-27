package eventstream

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"edgetelemetry/internal/model"
	"edgetelemetry/internal/store"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
}

func TestRouteBySeverity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	dir := t.TempDir()
	r := NewRouter(dir, "", st)

	critical := &model.Event{DeviceID: "d", RuleName: "r", RuleType: model.RuleTypeThreshold, Severity: model.SeverityCritical, HitValue: "1", OccurredAtMS: 1, Status: model.EventStateCreated}
	id, _ := st.InsertEvent(critical)
	if err := r.Route(critical, id); err != nil {
		t.Fatalf("route critical: %v", err)
	}
	if critical.RoutedStream != "file_stream" {
		t.Fatalf("critical stream = %q", critical.RoutedStream)
	}

	warning := &model.Event{DeviceID: "d", RuleName: "r", RuleType: model.RuleTypeThreshold, Severity: model.SeverityWarning, HitValue: "1", OccurredAtMS: 2, Status: model.EventStateCreated}
	id2, _ := st.InsertEvent(warning)
	if err := r.Route(warning, id2); err != nil {
		t.Fatalf("route warning: %v", err)
	}
	if warning.RoutedStream != "stdout_stream" {
		t.Fatalf("warning stream = %q", warning.RoutedStream)
	}

	n, _ := st.CountRouteLogs()
	if n != 2 {
		t.Fatalf("route logs = %d", n)
	}
}

func TestRouteUpdatesEventStatus(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	st, _ := store.Open(path)
	defer st.Close()

	r := NewRouter(t.TempDir(), "", st)
	ev := &model.Event{DeviceID: "d", RuleName: "r", RuleType: model.RuleTypeThreshold, Severity: model.SeverityInfo, HitValue: "1", OccurredAtMS: 1, Status: model.EventStateCreated}
	id, _ := st.InsertEvent(ev)
	if err := r.Route(ev, id); err != nil {
		t.Fatalf("route: %v", err)
	}
	if ev.Status != model.EventStateRouted {
		t.Fatalf("status = %q", ev.Status)
	}
}

func TestFileStreamWriteFailureMarksFailed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	st, _ := store.Open(path)
	defer st.Close()

	r := NewRouter(t.TempDir(), "", st)
	// Point the file stream at a path whose parent is a regular file, which
	// forces MkdirAll to fail and therefore the write to fail.
	blocker := filepath.Join(t.TempDir(), "blocker")
	writeFile(t, blocker, "x")
	r.streams["file_stream"] = &fileStream{name: "file_stream", path: filepath.Join(blocker, "x.log")}

	ev := &model.Event{DeviceID: "d", RuleName: "r", RuleType: model.RuleTypeThreshold, Severity: model.SeverityCritical, HitValue: "1", OccurredAtMS: 1, Status: model.EventStateCreated}
	id, _ := st.InsertEvent(ev)
	if err := r.Route(ev, id); err != nil {
		t.Fatalf("route should not return error on stream failure: %v", err)
	}
	if ev.Status != model.EventStateFailed {
		t.Fatalf("status = %q, want failed", ev.Status)
	}
}

func TestErrorEventRoutePersistsAndUpdatesExactlyOnce(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	streamDir := t.TempDir()
	const streamFile = "errors.log"
	r := NewRouter(streamDir, streamFile, st)
	ev := &model.Event{
		DeviceID:     "device-error-1",
		RuleName:     "temperature-high",
		RuleType:     model.RuleTypeThreshold,
		Severity:     model.SeverityError,
		HitValue:     "91.5",
		OccurredAtMS: 1,
		Status:       model.EventStateCreated,
	}

	start := make(chan struct{})
	ready := make(chan struct{}, 2)
	inserted := make(chan struct{})
	var wg sync.WaitGroup
	var eventID int64
	var insertErr error
	var routeErr error

	wg.Add(2)
	go func() {
		defer wg.Done()
		ready <- struct{}{}
		<-start
		eventID, insertErr = st.InsertEvent(ev)
		close(inserted)
	}()
	go func() {
		defer wg.Done()
		ready <- struct{}{}
		<-start
		<-inserted
		if insertErr == nil {
			routeErr = r.Route(ev, eventID)
		}
	}()

	<-ready
	<-ready
	close(start)
	wg.Wait()

	if insertErr != nil {
		t.Fatalf("insert event: %v", insertErr)
	}
	if routeErr != nil {
		t.Fatalf("route error event: %v", routeErr)
	}
	if ev.RoutedStream != "file_stream" {
		t.Fatalf("routed stream = %q, want file_stream", ev.RoutedStream)
	}
	if ev.Status != model.EventStateRouted {
		t.Fatalf("status = %q, want %q", ev.Status, model.EventStateRouted)
	}

	logs, err := st.CountRouteLogs()
	if err != nil {
		t.Fatalf("count route logs: %v", err)
	}
	if logs != 1 {
		t.Fatalf("route logs = %d, want exactly 1", logs)
	}

	f, err := os.Open(filepath.Join(streamDir, streamFile))
	if err != nil {
		t.Fatalf("open routed event file: %v", err)
	}
	defer f.Close()

	decoder := json.NewDecoder(f)
	var persisted model.Event
	if err := decoder.Decode(&persisted); err != nil {
		t.Fatalf("decode persisted event: %v", err)
	}
	if persisted.DeviceID != ev.DeviceID || persisted.RuleName != ev.RuleName || persisted.Severity != model.SeverityError {
		t.Fatalf("persisted event = %+v, want device %q rule %q severity %q", persisted, ev.DeviceID, ev.RuleName, model.SeverityError)
	}
	var extra model.Event
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Fatalf("second persisted event decode error = %v, want EOF", err)
	}
}
