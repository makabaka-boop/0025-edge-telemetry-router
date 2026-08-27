// Package rules evaluates threshold and state migration rules over parsed
// frames and device state, producing events for the event stream.
//
// Threshold rules compare numeric fields against fixed boundaries and directly
// raise the device state (warning or critical). A state migration event is
// emitted whenever the effective state changes between a frame and the stored
// previous state, giving operators a full audit trail of transitions.
package rules

import (
	"fmt"

	"edgetelemetry/internal/model"
)

// Engine evaluates rules for a given device type. The threshold rules are
// registered per device_type; migration events are synthesized generically.
type Engine struct {
	thresholdRules map[string][]ThresholdRule // keyed by device_type
}

// NewEngine returns an engine populated with built-in rules.
func NewEngine() *Engine {
	e := &Engine{thresholdRules: map[string][]ThresholdRule{}}
	e.addThresholdRules()
	return e
}

func (e *Engine) addThresholdRules() {
	e.thresholdRules["temp_sensor_v1"] = []ThresholdRule{
		{Name: "high_temperature", Field: "temperature", Operator: ">=", Value: 80, Severity: model.SeverityWarning, HitState: model.DeviceStateWarning},
		{Name: "critical_temperature", Field: "temperature", Operator: ">=", Value: 100, Severity: model.SeverityCritical, HitState: model.DeviceStateCritical},
	}
	e.thresholdRules["water_meter_v1"] = []ThresholdRule{
		{Name: "high_flow", Field: "flow_rate", Operator: ">=", Value: 500, Severity: model.SeverityWarning, HitState: model.DeviceStateWarning},
		{Name: "critical_flow", Field: "flow_rate", Operator: ">=", Value: 900, Severity: model.SeverityCritical, HitState: model.DeviceStateCritical},
	}
	e.thresholdRules["air_quality_v1"] = []ThresholdRule{
		{Name: "high_pm25", Field: "pm25", Operator: ">=", Value: 150, Severity: model.SeverityWarning, HitState: model.DeviceStateWarning},
		{Name: "critical_pm25", Field: "pm25", Operator: ">=", Value: 300, Severity: model.SeverityCritical, HitState: model.DeviceStateCritical},
		{Name: "high_co2", Field: "co2", Operator: ">=", Value: 1000, Severity: model.SeverityWarning, HitState: model.DeviceStateWarning},
	}
	e.thresholdRules["power_meter_v1"] = []ThresholdRule{
		{Name: "overload_warning", Field: "power", Operator: ">=", Value: 3000, Severity: model.SeverityWarning, HitState: model.DeviceStateWarning},
		{Name: "overload_critical", Field: "power", Operator: ">=", Value: 5000, Severity: model.SeverityCritical, HitState: model.DeviceStateCritical},
	}
	e.thresholdRules["gps_tracker_v1"] = []ThresholdRule{
		{Name: "overspeed_warning", Field: "speed_kmh", Operator: ">=", Value: 120, Severity: model.SeverityWarning, HitState: model.DeviceStateWarning},
		{Name: "overspeed_critical", Field: "speed_kmh", Operator: ">=", Value: 160, Severity: model.SeverityCritical, HitState: model.DeviceStateCritical},
	}
}

// ThresholdRules returns the rules registered for a device type.
func (e *Engine) ThresholdRules(deviceType string) []ThresholdRule {
	return e.thresholdRules[deviceType]
}

// Evaluation is the outcome of running the rule engine over a parsed frame.
type Evaluation struct {
	Events       []model.Event
	NewState     string
	HitRuleNames []string
	HitValues    map[string]string
}

// Evaluate runs threshold and migration rules, returning events and the new
// device state. previousState is the current stored device state.
func (e *Engine) Evaluate(deviceType string, parsed *model.ParsedFrame, previousState string) *Evaluation {
	ev := &Evaluation{
		Events:    []model.Event{},
		NewState:  previousState,
		HitValues: map[string]string{},
	}

	for _, r := range e.thresholdRules[deviceType] {
		var hit string
		if !r.Matches(parsed.Frame.Fields, &hit) {
			continue
		}
		ev.Events = append(ev.Events, r.event(parsed.Frame.DeviceID, hit, parsed.Frame.TimestampMS))
		ev.HitRuleNames = append(ev.HitRuleNames, r.Name)
		ev.HitValues[r.Name] = hit
		ev.NewState = migrateState(ev.NewState, r.HitState)
	}

	// When no threshold rule fired and the device is not already normal, apply
	// the recovery rule so the state can flow back down once the alarm condition
	// clears.
	if len(ev.HitRuleNames) == 0 && ev.NewState != model.DeviceStateNormal {
		if rec, ok := recoveryRules[deviceType]; ok && rec.Matches(parsed.Frame.Fields) {
			ev.Events = append(ev.Events, recoveryEvent(parsed.Frame.DeviceID, ev.NewState, rec.ToState, parsed.Frame.TimestampMS))
			ev.NewState = rec.ToState
		}
	}

	if ev.NewState != previousState {
		ev.Events = append(ev.Events, migrationEvent(parsed.Frame.DeviceID, previousState, ev.NewState, parsed.Frame.TimestampMS))
	}
	return ev
}

// String returns a compact description for debugging.
func (e *Evaluation) String() string {
	return fmt.Sprintf("events=%d state=%s", len(e.Events), e.NewState)
}
