package parser

import (
	"math"
	"strconv"
	"strings"

	"edgetelemetry/internal/model"
)

// fieldSpec declares a single field expected on a device type. Each spec
// carries a name, whether it is mandatory, and an optional numeric range so
// parsers can reject out-of-range telemetry before it enters the store.
type fieldSpec struct {
	Name     string
	Required bool
	Numeric  bool
	Min      float64
	Max      float64
	HasRange bool
}

// validateFields checks every declared spec against the normalized field map.
// It returns a *model.APIError describing the first violation, or nil when the
// payload is acceptable. Non-numeric values for numeric fields are rejected as
// malformed so downstream threshold rules always receive parseable numbers.
func validateFields(fields map[string]string, specs []fieldSpec) error {
	for _, spec := range specs {
		raw, ok := fields[spec.Name]
		if !ok || raw == "" {
			if spec.Required {
				return model.Malformed("missing field " + spec.Name)
			}
			continue
		}
		if spec.Numeric {
			v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
			if err != nil {
				return model.Malformed("field " + spec.Name + " is not numeric")
			}
			if spec.HasRange && (v < spec.Min || v > spec.Max) {
				return model.Malformed("field " + spec.Name + " out of range")
			}
		}
	}
	return nil
}

// newParsed builds a ParsedFrame after a parser-specific validation passed. It
// normalizes the fields, stuffs the raw payload and records the parser's
// identity so the service layer can persist the correct metadata.
func newParsed(p Parser, f model.IngestFrame, normalized map[string]string) *model.ParsedFrame {
	f.Fields = normalized
	return &model.ParsedFrame{
		Frame:       f,
		ParserName:  p.Type(),
		DisplayName: p.DisplayName(),
		Firmware:    p.Firmware(),
		CRCValid:    true,
	}
}

// airQualityParser handles device_type "air_quality_v1".
type airQualityParser struct{}

func (p airQualityParser) Type() string        { return "air_quality_v1" }
func (p airQualityParser) DisplayName() string { return "Air Quality Sensor v1" }
func (p airQualityParser) Firmware() string    { return "aqfw-1.0.4" }

func (p airQualityParser) Parse(f model.IngestFrame) (*model.ParsedFrame, error) {
	fields := NormalizeFields(f.Fields)
	specs := []fieldSpec{
		{Name: "pm25", Required: true, Numeric: true, Min: 0, Max: 1000, HasRange: true},
		{Name: "co2", Required: false, Numeric: true, Min: 0, Max: 5000, HasRange: true},
	}
	if err := validateFields(fields, specs); err != nil {
		return nil, err
	}
	expect := ComputeFrameCRC(f.DeviceType, f.DeviceID, f.SeqNo, f.TimestampMS, encodeFields(fields))
	if f.CRC != expect {
		return nil, model.CRCInvalid("crc mismatch")
	}
	return newParsed(p, f, fields), nil
}

// powerMeterParser handles device_type "power_meter_v1".
type powerMeterParser struct{}

func (p powerMeterParser) Type() string        { return "power_meter_v1" }
func (p powerMeterParser) DisplayName() string { return "Power Meter v1" }
func (p powerMeterParser) Firmware() string    { return "pwfw-3.1.2" }

func (p powerMeterParser) Parse(f model.IngestFrame) (*model.ParsedFrame, error) {
	fields := NormalizeFields(f.Fields)
	specs := []fieldSpec{
		{Name: "voltage", Required: true, Numeric: true, Min: 0, Max: math.MaxFloat64, HasRange: true},
		{Name: "current", Required: true, Numeric: true, Min: 0, Max: math.MaxFloat64, HasRange: true},
		{Name: "power", Required: false, Numeric: true, Min: 0, Max: math.MaxFloat64, HasRange: true},
	}
	if err := validateFields(fields, specs); err != nil {
		return nil, err
	}
	expect := ComputeFrameCRC(f.DeviceType, f.DeviceID, f.SeqNo, f.TimestampMS, encodeFields(fields))
	if f.CRC != expect {
		return nil, model.CRCInvalid("crc mismatch")
	}
	return newParsed(p, f, fields), nil
}

// gpsTrackerParser handles device_type "gps_tracker_v1".
type gpsTrackerParser struct{}

func (p gpsTrackerParser) Type() string        { return "gps_tracker_v1" }
func (p gpsTrackerParser) DisplayName() string { return "GPS Tracker v1" }
func (p gpsTrackerParser) Firmware() string    { return "gpsfw-0.9.7" }

func (p gpsTrackerParser) Parse(f model.IngestFrame) (*model.ParsedFrame, error) {
	fields := NormalizeFields(f.Fields)
	specs := []fieldSpec{
		{Name: "latitude", Required: true, Numeric: true, Min: -90, Max: 90, HasRange: true},
		{Name: "longitude", Required: true, Numeric: true, Min: -180, Max: 180, HasRange: true},
		{Name: "speed_kmh", Required: false, Numeric: true, Min: 0, Max: 500, HasRange: true},
	}
	if err := validateFields(fields, specs); err != nil {
		return nil, err
	}
	expect := ComputeFrameCRC(f.DeviceType, f.DeviceID, f.SeqNo, f.TimestampMS, encodeFields(fields))
	if f.CRC != expect {
		return nil, model.CRCInvalid("crc mismatch")
	}
	return newParsed(p, f, fields), nil
}
