// Package model defines shared entities, status constants and error codes
// used across the telemetry pipeline.
package model

import "strings"

// Device states.
const (
	DeviceStateNormal   = "normal"
	DeviceStateWarning  = "warning"
	DeviceStateCritical = "critical"
	DeviceStateOffline  = "offline"
)

// Frame processing states.
const (
	FrameStateReceived  = "received"
	FrameStateValidated = "validated"
	FrameStateParsed    = "parsed"
	FrameStateProcessed = "processed"
	FrameStateRejected  = "rejected"
)

// Event states.
const (
	EventStateCreated = "created"
	EventStateRouted  = "routed"
	EventStateFailed  = "failed"
)

// Severity levels.
const (
	SeverityInfo     = "info"
	SeverityWarning  = "warning"
	SeverityCritical = "critical"
	SeverityError    = "error"
)

// Content types accepted by the ingest endpoint.
const (
	ContentTypeJSON   = "application/json"
	ContentTypeBinary = "application/octet-stream"
	BinaryMagicNumber = 0xE701
	BinaryVersion     = 1
)

// Rule types.
const (
	RuleTypeThreshold = "threshold"
	RuleTypeMigration = "migration"
)

// Error codes used in the unified error response.
const (
	CodeMalformed        = "malformed_frame"
	CodeUnsupportedType  = "unsupported_device_type"
	CodeDuplicate        = "duplicate_sequence"
	CodeCRCInvalid       = "crc_invalid"
	CodeTimestampExpired = "timestamp_expired"
	CodeDeviceIDInvalid  = "device_id_invalid"
	CodeSeqNoInvalid     = "seq_no_invalid"
	CodeStoreWriteFailed = "store_write_failed"
	CodeDeviceNotFound   = "device_not_found"
	CodeInvalidQuery     = "invalid_query_parameter"
	CodeInternal         = "internal_error"
)

// Device is the persisted representation of a registered edge device.
type Device struct {
	DeviceID        string            `json:"device_id"`
	DeviceType      string            `json:"device_type"`
	DeviceName      string            `json:"device_name"`
	FirmwareVersion string            `json:"firmware_version"`
	State           string            `json:"state"`
	LastSeenAtMS    int64             `json:"last_seen_at_ms"`
	FirstSeenAtMS   int64             `json:"first_seen_at_ms"`
	CreatedAtMS     int64             `json:"created_at_ms"`
	UpdatedAtMS     int64             `json:"updated_at_ms"`
	LastFields      map[string]string `json:"last_fields"`
}

// IngestFrame is the unified frame object produced by transport decoding.
type IngestFrame struct {
	DeviceID    string            `json:"device_id"`
	DeviceType  string            `json:"device_type"`
	SeqNo       uint32            `json:"seq_no"`
	TimestampMS int64             `json:"timestamp_ms"`
	CRC         uint32            `json:"crc"`
	Fields      map[string]string `json:"fields"`
	Format      string            `json:"format"`
	RawPayload  []byte            `json:"raw_payload"`
}

// ParsedFrame carries the validation result and parsed business fields.
type ParsedFrame struct {
	Frame       IngestFrame
	ParserName  string
	DisplayName string
	Firmware    string
	CRCValid    bool
	ErrCode     string
	ErrMessage  string
}

// FieldChange represents a single field value transition.
type FieldChange struct {
	FieldName string `json:"field_name"`
	OldValue  string `json:"old_value"`
	NewValue  string `json:"new_value"`
	Source    string `json:"source"`
}

// Event is produced by the rule engine and routed by the event stream.
type Event struct {
	DeviceID     string `json:"device_id"`
	RuleName     string `json:"rule_name"`
	RuleType     string `json:"rule_type"`
	Severity     string `json:"severity"`
	HitValue     string `json:"hit_value"`
	OccurredAtMS int64  `json:"occurred_at_ms"`
	Status       string `json:"status"`
	RoutedStream string `json:"routed_stream,omitempty"`
}

// EventItem is the query-friendly representation of a persisted event.
type EventItem struct {
	ID           int64  `json:"id"`
	DeviceID     string `json:"device_id"`
	RuleName     string `json:"rule_name"`
	RuleType     string `json:"rule_type"`
	Severity     string `json:"severity"`
	HitValue     string `json:"hit_value"`
	OccurredAtMS int64  `json:"occurred_at_ms"`
	CreatedAtMS  int64  `json:"created_at_ms"`
	Status       string `json:"status"`
	RoutedStream string `json:"routed_stream"`
}

// RouteLog records a single routing attempt for an event.
type RouteLog struct {
	EventID      int64  `json:"event_id"`
	StreamName   string `json:"stream_name"`
	Severity     string `json:"severity"`
	RoutedAtMS   int64  `json:"routed_at_ms"`
	Success      bool   `json:"success"`
	ErrorMessage string `json:"error_message,omitempty"`
}

// IngestResult is returned to the client after a successful ingest.
type IngestResult struct {
	FrameID  int64   `json:"frame_id"`
	Status   string  `json:"status"`
	EventIDs []int64 `json:"event_ids"`
}

// NormalizeField strips surrounding whitespace and lowercases known tokens.
func NormalizeField(v string) string { return strings.TrimSpace(v) }

// IsSafeDeviceID rejects empty or oversized device identifiers.
func IsSafeDeviceID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for _, r := range id {
		if r <= 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}
