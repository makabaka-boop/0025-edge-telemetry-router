// Package transport exposes the HTTP API and maps errors to status codes.
package transport

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"edgetelemetry/internal/model"
	"edgetelemetry/internal/parser"
	"edgetelemetry/internal/service"
	"edgetelemetry/internal/store"
)

const maxBodyBytes = 1 << 20

// Handler bundles the service and provides HTTP routing.
type Handler struct {
	svc *service.Service
	mux http.Handler
}

// NewHandler builds the router with all documented endpoints and applies the
// logging/recovery middleware chain around the outer mux.
func NewHandler(svc *service.Service) *Handler {
	h := &Handler{svc: svc}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/ingest", h.ingest)
	mux.HandleFunc("/api/v1/events", h.events)
	mux.HandleFunc("/api/v1/devices/", h.device)
	mux.HandleFunc("/healthz", h.healthz)
	h.mux = applyMiddleware(mux)
	return h
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) ingest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, model.Internal("method not allowed"))
		return
	}
	// Read the full body, bounded by maxBodyBytes. This covers both known
	// length and streamed (unknown length / chunked transfer) telemetry: the
	// LimitReader drains r.Body until EOF in both cases. The previous code
	// routed unknown-length requests through an async helper that derived its
	// context from r.Context() and cancelled it as soon as the helper
	// returned, racing ahead of the read goroutine and surfacing every
	// streamed frame as 400 "unable to read body".
	body, err := parser.ReadAll(r.Body, maxBodyBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, model.Malformed("unable to read body"))
		return
	}

	var result *parser.DecodeResult
	ct := r.Header.Get("Content-Type")
	switch {
	case strings.HasPrefix(ct, model.ContentTypeJSON):
		result, err = parser.DecodeJSON(body)
	case strings.HasPrefix(ct, model.ContentTypeBinary):
		result, err = parser.DecodeBinary(body)
	default:
		writeError(w, http.StatusBadRequest, model.Malformed("unsupported content type"))
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, model.Malformed("frame decode failed"))
		return
	}

	res, err := h.svc.Ingest(result.Frame, result.RawPayload)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusAccepted, res)
}

func (h *Handler) events(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, model.Internal("method not allowed"))
		return
	}
	q := r.URL.Query()
	f := store.EventFilter{
		DeviceID: q.Get("device_id"),
		Severity: q.Get("severity"),
		RuleName: q.Get("rule_name"),
	}
	if f.Severity != "" && !validSeverity(f.Severity) {
		writeError(w, http.StatusBadRequest, model.InvalidQuery("severity"))
		return
	}
	var err error
	if q.Get("from_ms") != "" {
		if f.FromMS, err = parseInt64(q.Get("from_ms")); err != nil {
			writeError(w, http.StatusBadRequest, model.InvalidQuery("from_ms"))
			return
		}
	}
	if q.Get("to_ms") != "" {
		if f.ToMS, err = parseInt64(q.Get("to_ms")); err != nil {
			writeError(w, http.StatusBadRequest, model.InvalidQuery("to_ms"))
			return
		}
	}
	if q.Get("limit") != "" {
		if f.Limit, err = parseInt(q.Get("limit")); err != nil || f.Limit < 0 {
			writeError(w, http.StatusBadRequest, model.InvalidQuery("limit"))
			return
		}
	}
	if q.Get("offset") != "" {
		if f.Offset, err = parseInt(q.Get("offset")); err != nil || f.Offset < 0 {
			writeError(w, http.StatusBadRequest, model.InvalidQuery("offset"))
			return
		}
	}
	if f.FromMS > 0 && f.ToMS > 0 && f.FromMS > f.ToMS {
		writeError(w, http.StatusBadRequest, model.InvalidQuery("from_ms must not exceed to_ms"))
		return
	}
	page, err := h.svc.QueryEvents(f)
	if err != nil {
		writeError(w, http.StatusInternalServerError, model.Internal(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handler) device(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, model.Internal("method not allowed"))
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/devices/")
	if id == "" {
		writeError(w, http.StatusBadRequest, model.InvalidQuery("device id"))
		return
	}
	d, err := h.svc.GetDevice(id)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"device_id":       d.DeviceID,
		"device_type":     d.DeviceType,
		"state":           d.State,
		"last_seen_at_ms": d.LastSeenAtMS,
		"last_fields":     d.LastFields,
	})
}

func (h *Handler) healthz(w http.ResponseWriter, r *http.Request) {
	status := "ok"
	code := http.StatusOK
	if err := h.svc.Health(); err != nil {
		status = "degraded"
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, map[string]any{
		"status":  status,
		"time_ms": store.NowMS(),
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	if ae, ok := err.(*model.APIError); ok {
		writeJSON(w, status, ae)
		return
	}
	writeJSON(w, status, model.Internal(err.Error()))
}

func statusFor(err error) int {
	if ae, ok := err.(*model.APIError); ok {
		switch ae.Code {
		case model.CodeMalformed:
			return http.StatusBadRequest
		case model.CodeUnsupportedType:
			return http.StatusNotFound
		case model.CodeDuplicate:
			return http.StatusConflict
		case model.CodeCRCInvalid, model.CodeTimestampExpired, model.CodeDeviceIDInvalid, model.CodeSeqNoInvalid:
			return http.StatusUnprocessableEntity
		case model.CodeStoreWriteFailed:
			return http.StatusInternalServerError
		case model.CodeDeviceNotFound:
			return http.StatusNotFound
		}
	}
	return http.StatusInternalServerError
}

func parseInt64(s string) (int64, error) { return strconv.ParseInt(s, 10, 64) }

func parseInt(s string) (int, error) { return strconv.Atoi(s) }

// validSeverity reports whether a severity query parameter is one of the
// documented severity levels, rejecting arbitrary strings before they reach
// the store query.
func validSeverity(s string) bool {
	switch s {
	case model.SeverityInfo, model.SeverityWarning, model.SeverityCritical, model.SeverityError:
		return true
	default:
		return false
	}
}
