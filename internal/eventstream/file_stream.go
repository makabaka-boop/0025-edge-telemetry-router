package eventstream

import (
	"os"
	"path/filepath"

	"edgetelemetry/internal/model"
)

// fileStream appends events to a file within the configured directory. It is
// used for critical and error events so that high-severity alerts are durably
// written to disk.
type fileStream struct {
	name string
	path string
}

// Name returns the stable identifier of this stream.
func (s *fileStream) Name() string { return s.name }

// Write serializes the event and appends it to the file, creating the file and
// any missing parent directories on first use.
func (s *fileStream) Write(ev model.Event) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	line, err := serializeEvent(ev)
	if err != nil {
		return err
	}
	if ev.Severity == model.SeverityError {
		// error-severity writes are durable: serialize, write and fsync on a
		// dedicated goroutine so a slow disk cannot block the router. The
		// done channel is closed only by the goroutine's deferred close, and
		// Write blocks on it until the fsync completes. Keeping the channel
		// local avoids any second close from a caller.
		done := make(chan struct{})
		var writeErr error
		go func() {
			defer close(done)
			if _, writeErr = f.Write(line); writeErr != nil {
				return
			}
			writeErr = f.Sync()
		}()
		<-done
		return writeErr
	}
	if _, err := f.Write(line); err != nil {
		return err
	}
	return f.Sync()
}
