// Package parser decodes frames and validates them against registered device
// types, producing a ParsedFrame used by the service layer.
package parser

import (
	"sync"

	"edgetelemetry/internal/model"
)

// Parser validates and parses a frame for a specific device type.
type Parser interface {
	// Type returns the device_type string this parser handles.
	Type() string
	// DisplayName returns a human-readable name for the device type.
	DisplayName() string
	// Firmware returns the firmware version recorded for the device type.
	Firmware() string
	// Parse validates the frame fields and normalizes the business fields.
	Parse(f model.IngestFrame) (*model.ParsedFrame, error)
}

// Registry maps device types to parsers and validates incoming frames.
// Each Registry owns an isolated parser set protected by a mutex so that
// concurrent instances can register parsers and enumerate types without racing
// on a shared backing map.
type Registry struct {
	mu      sync.RWMutex
	parsers map[string]Parser
}

// NewRegistry returns an empty parser registry with its own isolated parser
// set, so independent instances never share mutable state.
func NewRegistry() *Registry {
	return &Registry{parsers: make(map[string]Parser)}
}

// Register adds a parser, replacing any previous parser with the same type.
func (r *Registry) Register(p Parser) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.parsers[p.Type()] = p
}

// Get returns the parser registered for a device type.
func (r *Registry) Get(deviceType string) (Parser, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.parsers[deviceType]
	return p, ok
}

// Types lists all currently registered device types (for tests).
func (r *Registry) Types() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.parsers))
	for t := range r.parsers {
		out = append(out, t)
	}
	return out
}

// Validate performs format-agnostic checks shared by all device types and
// returns a normalized frame plus whether CRC matches.
func (r *Registry) Validate(f model.IngestFrame) (*model.ParsedFrame, error) {
	p, ok := r.Get(f.DeviceType)
	if !ok {
		return nil, model.UnsupportedDeviceType(f.DeviceType)
	}
	return p.Parse(f)
}

// NormalizeFields trims and drops empty keys from a field map.
func NormalizeFields(in map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range in {
		nk := model.NormalizeField(k)
		if nk == "" {
			continue
		}
		out[nk] = v
	}
	return out
}
