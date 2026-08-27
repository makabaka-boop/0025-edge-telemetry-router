package rules

import (
	"testing"

	"edgetelemetry/internal/model"
)

func TestThresholdRuleTriggers(t *testing.T) {
	e := NewEngine()
	parsed := &model.ParsedFrame{
		Frame: model.IngestFrame{
			DeviceID:    "dev-1",
			DeviceType:  "temp_sensor_v1",
			TimestampMS: 1700000000000,
			Fields:      map[string]string{"temperature": "95"},
		},
	}
	ev := e.Evaluate("temp_sensor_v1", parsed, model.DeviceStateNormal)
	if ev.NewState != model.DeviceStateWarning {
		t.Fatalf("state = %q", ev.NewState)
	}
	if len(ev.Events) == 0 {
		t.Fatal("expected events")
	}
	found := false
	for _, event := range ev.Events {
		if event.RuleName == "high_temperature" && event.RuleType == model.RuleTypeThreshold {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing threshold event: %+v", ev.Events)
	}
}

func TestCriticalThreshold(t *testing.T) {
	e := NewEngine()
	parsed := &model.ParsedFrame{
		Frame: model.IngestFrame{
			DeviceID:   "dev-1",
			DeviceType: "temp_sensor_v1",
			Fields:     map[string]string{"temperature": "105"},
		},
	}
	ev := e.Evaluate("temp_sensor_v1", parsed, model.DeviceStateNormal)
	if ev.NewState != model.DeviceStateCritical {
		t.Fatalf("state = %q", ev.NewState)
	}
	if len(ev.Events) < 2 {
		t.Fatalf("expected threshold + migration events, got %d", len(ev.Events))
	}
}

func TestStateMigrationEvent(t *testing.T) {
	e := NewEngine()
	parsed := &model.ParsedFrame{
		Frame: model.IngestFrame{
			DeviceID:   "dev-1",
			DeviceType: "temp_sensor_v1",
			Fields:     map[string]string{"temperature": "95"},
		},
	}
	ev := e.Evaluate("temp_sensor_v1", parsed, model.DeviceStateNormal)
	hasMigration := false
	for _, event := range ev.Events {
		if event.RuleName == "state_migration" && event.RuleType == model.RuleTypeMigration {
			hasMigration = true
		}
	}
	if !hasMigration {
		t.Fatalf("missing migration event: %+v", ev.Events)
	}
}

func TestNonNumericFieldNoTrigger(t *testing.T) {
	e := NewEngine()
	parsed := &model.ParsedFrame{
		Frame: model.IngestFrame{
			DeviceID:   "dev-1",
			DeviceType: "temp_sensor_v1",
			Fields:     map[string]string{"temperature": "hot"},
		},
	}
	ev := e.Evaluate("temp_sensor_v1", parsed, model.DeviceStateNormal)
	if ev.NewState != model.DeviceStateNormal {
		t.Fatalf("state = %q", ev.NewState)
	}
	if len(ev.Events) != 0 {
		t.Fatalf("unexpected events: %+v", ev.Events)
	}
}

func TestWaterMeterRule(t *testing.T) {
	e := NewEngine()
	parsed := &model.ParsedFrame{
		Frame: model.IngestFrame{
			DeviceID:   "dev-2",
			DeviceType: "water_meter_v1",
			Fields:     map[string]string{"flow_rate": "600"},
		},
	}
	ev := e.Evaluate("water_meter_v1", parsed, model.DeviceStateNormal)
	if ev.NewState != model.DeviceStateWarning {
		t.Fatalf("state = %q", ev.NewState)
	}
}

func TestRecoveryReturnsToNormal(t *testing.T) {
	e := NewEngine()
	parsed := &model.ParsedFrame{
		Frame: model.IngestFrame{
			DeviceID:   "dev-1",
			DeviceType: "temp_sensor_v1",
			Fields:     map[string]string{"temperature": "30"},
		},
	}
	ev := e.Evaluate("temp_sensor_v1", parsed, model.DeviceStateWarning)
	if ev.NewState != model.DeviceStateNormal {
		t.Fatalf("state = %q, want normal", ev.NewState)
	}
	hasRecovery := false
	for _, event := range ev.Events {
		if event.RuleName == "state_recovery" {
			hasRecovery = true
		}
	}
	if !hasRecovery {
		t.Fatalf("missing recovery event: %+v", ev.Events)
	}
}

func TestNoRecoveryWhenStillAlarming(t *testing.T) {
	e := NewEngine()
	parsed := &model.ParsedFrame{
		Frame: model.IngestFrame{
			DeviceID:   "dev-1",
			DeviceType: "temp_sensor_v1",
			Fields:     map[string]string{"temperature": "95"},
		},
	}
	ev := e.Evaluate("temp_sensor_v1", parsed, model.DeviceStateWarning)
	if ev.NewState != model.DeviceStateWarning {
		t.Fatalf("state = %q, want warning", ev.NewState)
	}
}

func TestMigrateStateKeepsHighest(t *testing.T) {
	if got := migrateState(model.DeviceStateCritical, model.DeviceStateWarning); got != model.DeviceStateCritical {
		t.Fatalf("got %q", got)
	}
	if got := migrateState(model.DeviceStateNormal, model.DeviceStateWarning); got != model.DeviceStateWarning {
		t.Fatalf("got %q", got)
	}
}
