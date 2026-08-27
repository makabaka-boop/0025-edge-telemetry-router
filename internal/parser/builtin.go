package parser

import (
	"sort"

	"edgetelemetry/internal/model"
)

// tempSensorParser handles device_type "temp_sensor_v1".
type tempSensorParser struct{}

func (p tempSensorParser) Type() string        { return "temp_sensor_v1" }
func (p tempSensorParser) DisplayName() string { return "Temperature Sensor v1" }
func (p tempSensorParser) Firmware() string    { return "tempfw-1.2.0" }

func (p tempSensorParser) Parse(f model.IngestFrame) (*model.ParsedFrame, error) {
	fields := NormalizeFields(f.Fields)
	if fields["temperature"] == "" {
		return nil, model.Malformed("missing field temperature")
	}
	expect := ComputeFrameCRC(f.DeviceType, f.DeviceID, f.SeqNo, f.TimestampMS, encodeFields(fields))
	if f.CRC != expect {
		return nil, model.CRCInvalid("crc mismatch")
	}
	return &model.ParsedFrame{
		Frame: model.IngestFrame{
			DeviceID:    f.DeviceID,
			DeviceType:  f.DeviceType,
			SeqNo:       f.SeqNo,
			TimestampMS: f.TimestampMS,
			CRC:         f.CRC,
			Fields:      fields,
			Format:      f.Format,
			RawPayload:  f.RawPayload,
		},
		ParserName:  p.Type(),
		DisplayName: p.DisplayName(),
		Firmware:    p.Firmware(),
		CRCValid:    true,
	}, nil
}

// waterMeterParser handles device_type "water_meter_v1".
type waterMeterParser struct{}

func (p waterMeterParser) Type() string        { return "water_meter_v1" }
func (p waterMeterParser) DisplayName() string { return "Water Meter v1" }
func (p waterMeterParser) Firmware() string    { return "wmfw-2.0.1" }

func (p waterMeterParser) Parse(f model.IngestFrame) (*model.ParsedFrame, error) {
	fields := NormalizeFields(f.Fields)
	if fields["flow_rate"] == "" {
		return nil, model.Malformed("missing field flow_rate")
	}
	expect := ComputeFrameCRC(f.DeviceType, f.DeviceID, f.SeqNo, f.TimestampMS, encodeFields(fields))
	if f.CRC != expect {
		return nil, model.CRCInvalid("crc mismatch")
	}
	return &model.ParsedFrame{
		Frame: model.IngestFrame{
			DeviceID:    f.DeviceID,
			DeviceType:  f.DeviceType,
			SeqNo:       f.SeqNo,
			TimestampMS: f.TimestampMS,
			CRC:         f.CRC,
			Fields:      fields,
			Format:      f.Format,
			RawPayload:  f.RawPayload,
		},
		ParserName:  p.Type(),
		DisplayName: p.DisplayName(),
		Firmware:    p.Firmware(),
		CRCValid:    true,
	}, nil
}

// encodeFields produces a deterministic byte representation of field values
// used to compute the expected frame CRC independent of map ordering.
func encodeFields(fields map[string]string) []byte {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	buf := []byte{}
	for _, k := range keys {
		buf = append(buf, k...)
		buf = append(buf, '=')
		buf = append(buf, fields[k]...)
		buf = append(buf, ';')
	}
	return buf
}
