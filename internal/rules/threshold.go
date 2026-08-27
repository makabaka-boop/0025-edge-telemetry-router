package rules

import (
	"strconv"

	"edgetelemetry/internal/model"
)

// ThresholdRule evaluates a single numeric field against a threshold. When the
// field matches the operator and boundary, an event with the configured
// severity is produced and the candidate device state progresses toward the
// HitState.
type ThresholdRule struct {
	Name     string
	Field    string
	Operator string // ">", ">=", "<", "<="
	Value    float64
	Severity string
	HitState string // device state to set when the rule hits
}

// Matches reports whether the rule fires given the current field values.
func (r ThresholdRule) Matches(fields map[string]string, hitValue *string) bool {
	raw, ok := fields[r.Field]
	if !ok || raw == "" {
		return false
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return false
	}
	matched := false
	switch r.Operator {
	case ">":
		matched = v > r.Value
	case ">=":
		matched = v >= r.Value
	case "<":
		matched = v < r.Value
	case "<=":
		matched = v <= r.Value
	}
	if matched {
		*hitValue = raw
	}
	return matched
}

// event builds the model.Event for a matched threshold rule.
func (r ThresholdRule) event(deviceID string, hitValue string, occurredAtMS int64) model.Event {
	return model.Event{
		DeviceID:     deviceID,
		RuleName:     r.Name,
		RuleType:     model.RuleTypeThreshold,
		Severity:     r.Severity,
		HitValue:     hitValue,
		OccurredAtMS: occurredAtMS,
		Status:       model.EventStateCreated,
	}
}
