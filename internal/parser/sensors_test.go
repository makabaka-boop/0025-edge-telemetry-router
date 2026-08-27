package parser

import (
	"testing"

	"edgetelemetry/internal/model"
)

func frameWith(deviceType, deviceID string, seqNo uint32, fields map[string]string) model.IngestFrame {
	crc := ComputeFieldsCRC(deviceType, deviceID, seqNo, 1700000000000, fields)
	return model.IngestFrame{
		DeviceID:    deviceID,
		DeviceType:  deviceType,
		SeqNo:       seqNo,
		TimestampMS: 1700000000000,
		CRC:         crc,
		Fields:      fields,
		Format:      model.ContentTypeJSON,
	}
}

func TestAirQualityParserOK(t *testing.T) {
	f := frameWith("air_quality_v1", "aq-1", 1, map[string]string{"pm25": "120", "co2": "800"})
	parsed, err := AirQualityParser().Parse(f)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.ParserName != "air_quality_v1" {
		t.Fatalf("parser = %q", parsed.ParserName)
	}
	if parsed.Frame.Fields["pm25"] != "120" {
		t.Fatalf("fields = %v", parsed.Frame.Fields)
	}
}

func TestAirQualityMissingRequired(t *testing.T) {
	f := frameWith("air_quality_v1", "aq-2", 1, map[string]string{"co2": "800"})
	if _, err := AirQualityParser().Parse(f); err == nil {
		t.Fatal("expected error for missing pm25")
	} else {
		assertCode(t, err, model.CodeMalformed)
	}
}

func TestAirQualityNonNumeric(t *testing.T) {
	f := frameWith("air_quality_v1", "aq-3", 1, map[string]string{"pm25": "abc"})
	if _, err := AirQualityParser().Parse(f); err == nil {
		t.Fatal("expected error for non-numeric pm25")
	} else {
		assertCode(t, err, model.CodeMalformed)
	}
}

func TestPowerMeterParserOK(t *testing.T) {
	f := frameWith("power_meter_v1", "pw-1", 1, map[string]string{"voltage": "220", "current": "15", "power": "3300"})
	parsed, err := PowerMeterParser().Parse(f)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.ParserName != "power_meter_v1" {
		t.Fatalf("parser = %q", parsed.ParserName)
	}
}

func TestPowerMeterMissingRequired(t *testing.T) {
	f := frameWith("power_meter_v1", "pw-2", 1, map[string]string{"voltage": "220"})
	if _, err := PowerMeterParser().Parse(f); err == nil {
		t.Fatal("expected error for missing current")
	} else {
		assertCode(t, err, model.CodeMalformed)
	}
}

func TestGPSTrackerOutOfRange(t *testing.T) {
	f := frameWith("gps_tracker_v1", "gps-1", 1, map[string]string{"latitude": "200", "longitude": "10"})
	if _, err := GPSTrackerParser().Parse(f); err == nil {
		t.Fatal("expected error for out-of-range latitude")
	} else {
		assertCode(t, err, model.CodeMalformed)
	}
}

func TestGPSTrackerOK(t *testing.T) {
	f := frameWith("gps_tracker_v1", "gps-2", 1, map[string]string{"latitude": "35.6", "longitude": "139.8", "speed_kmh": "160"})
	parsed, err := GPSTrackerParser().Parse(f)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.ParserName != "gps_tracker_v1" {
		t.Fatalf("parser = %q", parsed.ParserName)
	}
}

func TestRegistryIncludesAllBuiltins(t *testing.T) {
	r := NewRegistry()
	r.Register(TempSensorParser())
	r.Register(WaterMeterParser())
	r.Register(AirQualityParser())
	r.Register(PowerMeterParser())
	r.Register(GPSTrackerParser())
	types := r.Types()
	if len(types) != 5 {
		t.Fatalf("types = %v, want 5 entries", types)
	}
}
