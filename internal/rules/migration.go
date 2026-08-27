package rules

import "edgetelemetry/internal/model"

// stateRank assigns a numeric ordering to device states so that migrations can
// resolve to the most severe state. offline ranks above critical because it is
// terminal from the perspective of normal operation.
var stateRank = map[string]int{
	model.DeviceStateNormal:   0,
	model.DeviceStateWarning:  1,
	model.DeviceStateCritical: 2,
	model.DeviceStateOffline:  3,
}

// migrateState resolves the highest severity between the current and candidate
// states. This keeps a device that has already reached critical from being
// downgraded to warning by a subsequent lower-threshold hit.
func migrateState(current, candidate string) string {
	if stateRank[candidate] > stateRank[current] {
		return candidate
	}
	return current
}

// severityForState maps a device state to the event severity used when a
// migration event is emitted.
func severityForState(state string) string {
	switch state {
	case model.DeviceStateCritical:
		return model.SeverityCritical
	case model.DeviceStateOffline:
		return model.SeverityError
	case model.DeviceStateWarning:
		return model.SeverityWarning
	default:
		return model.SeverityInfo
	}
}

// migrationEvent builds the event emitted when a device state changes.
func migrationEvent(deviceID, previousState, newState string, occurredAtMS int64) model.Event {
	return model.Event{
		DeviceID:     deviceID,
		RuleName:     "state_migration",
		RuleType:     model.RuleTypeMigration,
		Severity:     severityForState(newState),
		HitValue:     previousState + "->" + newState,
		OccurredAtMS: occurredAtMS,
		Status:       model.EventStateCreated,
	}
}
