// Package service orchestrates the ingest pipeline: decode, validate,
// deduplicate, persist, evaluate rules, and route events.
package service

import (
	"errors"
	"time"

	"edgetelemetry/internal/eventstream"
	"edgetelemetry/internal/model"
	"edgetelemetry/internal/parser"
	"edgetelemetry/internal/rules"
	"edgetelemetry/internal/store"
)

// Service wires the parser registry, store, rule engine and event router.
type Service struct {
	registry  *parser.Registry
	validator *parser.Validator
	store     *store.Store
	engine    *rules.Engine
	router    *eventstream.Router
}

// NewService assembles a Service with the provided dependencies.
func NewService(reg *parser.Registry, st *store.Store, dir, criticalFile string, expireWindow time.Duration) *Service {
	return &Service{
		registry:  reg,
		validator: parser.NewValidator(expireWindow),
		store:     st,
		engine:    rules.NewEngine(),
		router:    eventstream.NewRouter(dir, criticalFile, st),
	}
}

// Ingest processes a decoded frame end to end and returns the ingest result.
func (s *Service) Ingest(f model.IngestFrame, raw []byte) (*model.IngestResult, error) {
	// Decode done by transport; validate here.
	if f.RawPayload == nil {
		f.RawPayload = raw
	}
	if err := s.validateIdentity(f); err != nil {
		return nil, err
	}

	parsed, err := s.registry.Validate(f)
	if err != nil {
		_ = s.store.RejectFrame(f, f.DeviceType, codeOf(err), msgOf(err))
		return nil, err
	}

	// Re-run full validation including timestamp and CRC on parsed fields.
	if err := s.validator.CheckValidations(parsed.Frame); err != nil {
		_ = s.store.RejectFrame(parsed.Frame, parsed.ParserName, codeOf(err), msgOf(err))
		return nil, err
	}

	// Idempotent deduplication: reject a previously processed (device_id,
	// seq_no) pair before touching any other state. This mirrors the store's
	// unique constraint but surfaces the 409 earlier and without side effects.
	if dup, err := s.store.FrameExists(f.DeviceID, f.SeqNo); err != nil {
		return nil, model.StoreWriteFailed(err.Error())
	} else if dup {
		return nil, model.DuplicateSequence(f.DeviceID)
	}

	// Compute field changes against previous device state.
	prev, _ := s.store.GetDevice(f.DeviceID)
	changes := computeChanges(prev, parsed.Frame.Fields)

	previousState := model.DeviceStateNormal
	if prev != nil {
		previousState = prev.State
	}

	frameID, err := s.store.PersistFrame(parsed.Frame, parsed.ParserName, parsed.DisplayName,
		parsed.Firmware, model.FrameStateProcessed, changes)
	if err != nil {
		if err == store.ErrDuplicateSequence {
			return nil, model.DuplicateSequence(f.DeviceID)
		}
		return nil, model.StoreWriteFailed(err.Error())
	}

	// Evaluate rules.
	eval := s.engine.Evaluate(f.DeviceType, parsed, previousState)

	// Persist state change if migration occurred.
	if eval.NewState != previousState {
		if err := s.store.UpdateDeviceState(f.DeviceID, eval.NewState, store.NowMS()); err != nil {
			return nil, model.StoreWriteFailed(err.Error())
		}
	}

	// Persist and route events.
	var eventIDs []int64
	for i := range eval.Events {
		ev := eval.Events[i]
		id, err := s.store.InsertEvent(&ev)
		if err != nil {
			return nil, model.StoreWriteFailed(err.Error())
		}
		if err := s.router.Route(&ev, id); err != nil {
			return nil, model.StoreWriteFailed(err.Error())
		}
		eventIDs = append(eventIDs, id)
	}

	return &model.IngestResult{
		FrameID:  frameID,
		Status:   model.FrameStateProcessed,
		EventIDs: eventIDs,
	}, nil
}

func (s *Service) validateIdentity(f model.IngestFrame) error {
	if !model.IsSafeDeviceID(f.DeviceID) {
		return model.DeviceIDInvalid(f.DeviceID)
	}
	if f.SeqNo == 0 {
		return model.SeqNoInvalid("seq_no must be greater than zero")
	}
	return nil
}

// GetDevice exposes device lookup for the transport layer.
func (s *Service) GetDevice(id string) (*model.Device, error) {
	d, err := s.store.GetDevice(id)
	if err == store.ErrDeviceNotFound {
		return nil, model.DeviceNotFound(id)
	}
	return d, err
}

// QueryEvents exposes event querying for the transport layer.
func (s *Service) QueryEvents(f store.EventFilter) (*store.EventPage, error) {
	return s.store.QueryEvents(f)
}

// Health verifies the store is reachable. It is used by the HTTP health check
// so a degraded database connection is surfaced rather than masked.
func (s *Service) Health() error {
	return s.store.Ping()
}

// RouteEvent persists an already-constructed event and dispatches it through
// the event router, recording a route log. It is used by the offline sweeper so
// background-generated events follow the same routing path as ingest events.
//
// An audit-write failure (the event_route_logs insert was rejected, e.g. by a
// trigger) is surfaced as an error wrapping eventstream.ErrRouteAudit so the
// caller can tell the offline sweep did not complete its audit trail, rather
// than silently reporting success. The event itself is still persisted and its
// status updated, so the returned id remains valid.
func (s *Service) RouteEvent(ev *model.Event) (int64, error) {
	id, err := s.store.InsertEvent(ev)
	if err != nil {
		return 0, model.StoreWriteFailed(err.Error())
	}
	if err := s.router.Route(ev, id); err != nil {
		if errors.Is(err, eventstream.ErrRouteAudit) {
			// The event was persisted but its route audit log could not be
			// recorded. Return the error (preserving the ErrRouteAudit
			// identity) so the sweeper reports a failed run instead of
			// masking an unaudited detection as success.
			return id, err
		}
		return id, model.StoreWriteFailed(err.Error())
	}
	return id, nil
}

func computeChanges(prev *model.Device, fields map[string]string) []model.FieldChange {
	if prev == nil {
		var changes []model.FieldChange
		for k, v := range fields {
			changes = append(changes, model.FieldChange{FieldName: k, OldValue: "", NewValue: v, Source: "ingest"})
		}
		return changes
	}
	var changes []model.FieldChange
	for k, v := range fields {
		old, ok := prev.LastFields[k]
		if !ok {
			old = ""
		}
		if old != v {
			changes = append(changes, model.FieldChange{FieldName: k, OldValue: old, NewValue: v, Source: "ingest"})
		}
	}
	return changes
}

func codeOf(err error) string {
	if ae, ok := err.(*model.APIError); ok {
		return ae.Code
	}
	return model.CodeInternal
}

func msgOf(err error) string {
	if ae, ok := err.(*model.APIError); ok {
		return ae.Message
	}
	if err != nil {
		return err.Error()
	}
	return ""
}
