package eventstream

import (
	"io"
	"os"

	"edgetelemetry/internal/model"
)

// stdoutStream writes events to an io.Writer (os.Stdout by default). It is
// used for warning and info events, which are surfaced to the operator console
// for live monitoring.
type stdoutStream struct {
	name string
	w    io.Writer
}

// Name returns the stable identifier of this stream.
func (s *stdoutStream) Name() string { return s.name }

// Write serializes the event and writes it to the underlying writer.
func (s *stdoutStream) Write(ev model.Event) error {
	line, err := serializeEvent(ev)
	if err != nil {
		return err
	}
	_, err = s.w.Write(line)
	return err
}

// defaultStdoutStream builds a stdoutStream bound to the process stdout.
func defaultStdoutStream() *stdoutStream {
	return &stdoutStream{name: "stdout_stream", w: os.Stdout}
}
