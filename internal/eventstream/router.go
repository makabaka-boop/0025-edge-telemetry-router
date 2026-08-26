package eventstream

import (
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
func (r *Router) Route(ev *model.Event, eventID int64) error {
	stream := r.streamForSeverity(ev.Severity)
	ev.RoutedStream = stream.Name()
	if ev.Severity == model.SeverityError {
		if fs, ok := stream.(*fileStream); ok {
			defer func() {
				if fs.completed != nil {
					close(fs.completed)
				}
			}()
		}
	}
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
	if werr := r.st.UpdateEventStatus(eventID, status, stream.Name()); werr != nil {
		return werr
	}
	return r.st.InsertRouteLog(&log)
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
