package eventstream

import (
	"fmt"
	"os"
	"path/filepath"

	"edgetelemetry/internal/model"
	"edgetelemetry/internal/store"
)

// Router maps severities to streams and records each routing attempt.
type Router struct {
	streams map[string]Stream
	st      *store.Store
	now     func() int64
}

// NewRouter builds a Router with the file and stdout streams configured. The
// criticalFile argument names the file sink for critical/error events; when
// empty it defaults to "critical.log" inside the stream directory.
func NewRouter(dir, criticalFile string, st *store.Store) *Router {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		dir = os.TempDir()
	}
	if criticalFile == "" {
		criticalFile = "critical.log"
	}
	criticalPath := filepath.Join(dir, criticalFile)
	r := &Router{
		streams: map[string]Stream{},
		st:      st,
		now:     store.NowMS,
	}
	r.streams["file_stream"] = &fileStream{name: "file_stream", path: criticalPath}
	r.streams["stdout_stream"] = defaultStdoutStream()
	return r
}

// Route dispatches an event to the appropriate stream and records a route log.
// It updates the event status to routed or failed accordingly. The event is
// still persisted even when the stream write fails so the failure is auditable.
//
// A failed stream write is not itself returned as an error: the event is marked
// failed and the failure is recorded for audit, mirroring the ingest path where
// the frame is still persisted. Persistence failures, however, are returned to
// the caller. When the store is closed the stream output (e.g. stdout) may
// still succeed, but the event status will not be updated and no route log will
// be written; surfacing that error prevents callers from mistaking a silent
// persistence loss for a successful route.
func (r *Router) Route(ev *model.Event, eventID int64) error {
	stream := r.streamForSeverity(ev.Severity)
	ev.RoutedStream = stream.Name()
	err := stream.Write(*ev)

	status := model.EventStateRouted
	log := model.RouteLog{
		EventID:    eventID,
		StreamName: stream.Name(),
		Severity:   ev.Severity,
		RoutedAtMS: r.now(),
		Success:    true,
	}
	if err != nil {
		status = model.EventStateFailed
		log.Success = false
		log.ErrorMessage = err.Error()
	}
	ev.Status = status

	// Persist the routing outcome. These writes are the audit backbone: the
	// event status must reflect the route result and a route log must exist for
	// traceability. Swallowing these errors would let a closed or broken store
	// produce a "successful" route with no status update and no audit row, so
	// the first persistence failure is propagated with its cause intact.
	if perr := r.st.UpdateEventStatus(eventID, status, stream.Name()); perr != nil {
		return fmt.Errorf("update event status: %w", perr)
	}
	if perr := r.st.InsertRouteLog(&log); perr != nil {
		return fmt.Errorf("insert route log: %w", perr)
	}
	return nil
}

// streamForSeverity resolves the destination stream for a severity level.
// critical/error events go to the file stream; everything else goes to stdout.
func (r *Router) streamForSeverity(severity string) Stream {
	switch severity {
	case model.SeverityCritical, model.SeverityError:
		return r.streams["file_stream"]
	default:
		return r.streams["stdout_stream"]
	}
}
