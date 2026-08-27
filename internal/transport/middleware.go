package transport

import (
	"log"
	"net/http"
	"runtime/debug"
	"time"

	"edgetelemetry/internal/model"
)

// statusRecorder wraps http.ResponseWriter to capture the status code written
// by a handler so the access log can report it after the request completes.
type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

// WriteHeader records the first status code and forwards it downstream.
func (r *statusRecorder) WriteHeader(code int) {
	if !r.wrote {
		r.status = code
		r.wrote = true
	}
	r.ResponseWriter.WriteHeader(code)
}

// Write records a 200 status when the handler never called WriteHeader.
func (r *statusRecorder) Write(b []byte) (int, error) {
	if !r.wrote {
		r.status = http.StatusOK
		r.wrote = true
	}
	return r.ResponseWriter.Write(b)
}

// recoverMiddleware converts a handler panic into a 500 response and logs the
// stack trace, preventing a single bad request from crashing the process.
func recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic serving %s %s: %v\n%s", r.Method, r.URL.Path, rec, debug.Stack())
				writeJSON(w, http.StatusInternalServerError, model.Internal("unexpected panic"))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// loggingMiddleware emits a single access log line per request with the method,
// path, status code and elapsed duration. It wraps the writer with a
// statusRecorder so the real status (including 4xx/5xx) is available.
func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Printf("%s %s -> %d (%s)", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Microsecond))
	})
}

// applyMiddleware composes the middleware chain: recovery runs first so it can
// catch panics from any inner handler, and logging wraps the outside so every
// request is observed exactly once.
func applyMiddleware(h http.Handler) http.Handler {
	return loggingMiddleware(recoverMiddleware(h))
}
