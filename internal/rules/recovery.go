package rules

import (
	"strconv"

	"edgetelemetry/internal/model"
)

// RecoveryRule drives a device state back toward normal when the monitored
// field leaves the warning band. It complements the upward threshold rules so
// that state migrations can flow in both directions, matching the documented
// "normal <-> warning <-> critical" transitions.
type RecoveryRule struct {
	Field   string
	Below   float64 // value must be strictly below this bound to recover
	ToState string  // target state when recovery fires (usually normal)
}

// Matches reports whether the field is present, numeric and below the recovery
// bound, meaning the previously raised state is no longer justified.
func (r RecoveryRule) Matches(fields map[string]string) bool {
	raw, ok := fields[r.Field]
	if !ok || raw == "" {
		return false
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return false
	}
	return v < r.Below
}

// recoveryRules maps each device type to its recovery rule. The recovery bound
// is derived from the lowest warning threshold so a value below that bound no
// longer suggests an alarm condition.
var recoveryRules = map[string]RecoveryRule{
	"temp_sensor_v1": {Field: "temperature", Below: 80, ToState: model.DeviceStateNormal},
	"water_meter_v1": {Field: "flow_rate", Below: 500, ToState: model.DeviceStateNormal},
	"air_quality_v1": {Field: "pm25", Below: 150, ToState: model.DeviceStateNormal},
	"power_meter_v1": {Field: "power", Below: 3000, ToState: model.DeviceStateNormal},
	"gps_tracker_v1": {Field: "speed_kmh", Below: 120, ToState: model.DeviceStateNormal},
}

// RecoveryRuleFor returns the recovery rule registered for a device type and
// whether one exists. It is part of the engine's public surface so callers can
// introspect the configured recovery semantics.
func (e *Engine) RecoveryRuleFor(deviceType string) (RecoveryRule, bool) {
	r, ok := recoveryRules[deviceType]
	return r, ok
}

// recoveryEvent builds the migration event emitted when a device recovers from
// an alarm state back to normal. It uses the migration rule type so it appears
// consistently alongside upward state transitions in the event audit trail.
func recoveryEvent(deviceID, fromState, toState string, occurredAtMS int64) model.Event {
	return model.Event{
		DeviceID:     deviceID,
		RuleName:     "state_recovery",
		RuleType:     model.RuleTypeMigration,
		Severity:     severityForState(toState),
		HitValue:     fromState + "->" + toState,
		OccurredAtMS: occurredAtMS,
		Status:       model.EventStateCreated,
	}
}
