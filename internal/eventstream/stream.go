// Package eventstream routes events by severity to file or stdout sinks and
// persists route logs.
//
// All events produced by the rule engine flow through the Router, which picks
// a Stream based on severity: critical/error events go to the file sink and
// warning/info events go to stdout. Each routing attempt is recorded in the
// event_route_logs table for auditability.
package eventstream

import (
	"encoding/json"
	"fmt"

	"edgetelemetry/internal/model"
)

// Stream writes a serialized event to some sink.
type Stream interface {
	Name() string
	Write(ev model.Event) error
}

// serializeEvent renders an event as a single JSON line. Both concrete stream
// implementations share this encoding so their output is consistent and can be
// consumed by downstream tooling.
func serializeEvent(ev model.Event) ([]byte, error) {
	line := struct {
		OccurredAtMS int64  `json:"occurred_at_ms"`
		DeviceID     string `json:"device_id"`
		RuleName     string `json:"rule_name"`
		RuleType     string `json:"rule_type"`
		Severity     string `json:"severity"`
		HitValue     string `json:"hit_value"`
		Status       string `json:"status"`
	}{
		OccurredAtMS: ev.OccurredAtMS,
		DeviceID:     ev.DeviceID,
		RuleName:     ev.RuleName,
		RuleType:     ev.RuleType,
		Severity:     ev.Severity,
		HitValue:     ev.HitValue,
		Status:       ev.Status,
	}
	b, err := json.Marshal(line)
	if err != nil {
		return nil, fmt.Errorf("serialize event: %w", err)
	}
	return append(b, '\n'), nil
}
