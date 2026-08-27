package parser

import (
	"encoding/json"
	"testing"
	"time"

	"edgetelemetry/internal/model"
)

func TestDecodeJSONNormal(t *testing.T) {
	body := []byte(`{"device_id":"dev-1","device_type":"temp_sensor_v1","seq_no":1,"timestamp_ms":1700000000000,"crc":123,"fields":{"temperature":"25"}}`)
	res, err := DecodeJSON(body)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if res.Frame.DeviceID != "dev-1" {
		t.Fatalf("device id = %q", res.Frame.DeviceID)
	}
	if res.Frame.Format != model.ContentTypeJSON {
		t.Fatalf("format = %q", res.Frame.Format)
	}
	if res.Frame.Fields["temperature"] != "25" {
		t.Fatalf("fields = %v", res.Frame.Fields)
	}
}

func TestDecodeJSONMalformed(t *testing.T) {
	if _, err := DecodeJSON([]byte(`{not json`)); err != ErrMalformed {
		t.Fatalf("want ErrMalformed, got %v", err)
	}
}

func TestDecodeBinaryRoundTrip(t *testing.T) {
	fields := map[string]string{"temperature": "30"}
	crc := ComputeFieldsCRC("temp_sensor_v1", "dev-2", 5, 1700000000000, fields)
	bin := encodeBinaryFrame(t, "temp_sensor_v1", "dev-2", 5, 1700000000000, crc, fields)
	res, err := DecodeBinary(bin)
	if err != nil {
		t.Fatalf("decode binary: %v", err)
	}
	if res.Frame.DeviceType != "temp_sensor_v1" || res.Frame.DeviceID != "dev-2" {
		t.Fatalf("frame = %+v", res.Frame)
	}
	if res.Frame.SeqNo != 5 {
		t.Fatalf("seq = %d", res.Frame.SeqNo)
	}
	if res.Frame.Fields["temperature"] != "30" {
		t.Fatalf("fields = %v", res.Frame.Fields)
	}
}

func TestDecodeBinaryBadMagic(t *testing.T) {
	bin := []byte{0x00, 0x00, 0x01}
	if _, err := DecodeBinary(bin); err != ErrMalformed {
		t.Fatalf("want ErrMalformed, got %v", err)
	}
}

func TestDecodeBinaryTruncated(t *testing.T) {
	if _, err := DecodeBinary([]byte{0xE7}); err != ErrMalformed {
		t.Fatalf("want ErrMalformed, got %v", err)
	}
}

func TestValidatorDeviceIDInvalid(t *testing.T) {
	v := NewValidator(time.Minute)
	f := model.IngestFrame{DeviceID: "", SeqNo: 1}
	err := v.CheckValidations(f)
	assertCode(t, err, model.CodeDeviceIDInvalid)
}

func TestValidatorSeqNoInvalid(t *testing.T) {
	v := NewValidator(time.Minute)
	f := model.IngestFrame{DeviceID: "dev", SeqNo: 0}
	err := v.CheckValidations(f)
	assertCode(t, err, model.CodeSeqNoInvalid)
}

func TestValidatorTimestampExpired(t *testing.T) {
	v := NewValidator(time.Minute)
	v.Now = func() time.Time { return time.UnixMilli(1700000000000) }
	f := model.IngestFrame{DeviceID: "dev", SeqNo: 1, TimestampMS: 1700000000000 - 120000}
	err := v.CheckValidations(f)
	assertCode(t, err, model.CodeTimestampExpired)
}

func TestValidatorCRCMismatch(t *testing.T) {
	v := NewValidator(time.Minute)
	v.Now = func() time.Time { return time.UnixMilli(1700000000000) }
	f := model.IngestFrame{DeviceID: "dev", SeqNo: 1, TimestampMS: 1700000000000, CRC: 5, Fields: map[string]string{"temperature": "20"}}
	err := v.CheckValidations(f)
	assertCode(t, err, model.CodeCRCInvalid)
}

func TestBuiltinParserCRC(t *testing.T) {
	fields := map[string]string{"temperature": "95"}
	crc := ComputeFieldsCRC("temp_sensor_v1", "dev-3", 7, 1700000000000, fields)
	f := model.IngestFrame{
		DeviceID:    "dev-3",
		DeviceType:  "temp_sensor_v1",
		SeqNo:       7,
		TimestampMS: 1700000000000,
		CRC:         crc,
		Fields:      fields,
		Format:      model.ContentTypeJSON,
	}
	parsed, err := TempSensorParser().Parse(f)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.ParserName != "temp_sensor_v1" {
		t.Fatalf("parser = %q", parsed.ParserName)
	}
}

func TestBuiltinParserBadCRC(t *testing.T) {
	fields := map[string]string{"temperature": "95"}
	f := model.IngestFrame{
		DeviceID:    "dev-3",
		DeviceType:  "temp_sensor_v1",
		SeqNo:       7,
		TimestampMS: 1700000000000,
		CRC:         999,
		Fields:      fields,
	}
	_, err := TempSensorParser().Parse(f)
	assertCode(t, err, model.CodeCRCInvalid)
}

func TestBuiltinParserMissingField(t *testing.T) {
	f := model.IngestFrame{
		DeviceID:    "dev-3",
		DeviceType:  "temp_sensor_v1",
		SeqNo:       7,
		TimestampMS: 1700000000000,
		Fields:      map[string]string{},
	}
	_, err := TempSensorParser().Parse(f)
	assertCode(t, err, model.CodeMalformed)
}

func TestRegistryUnsupported(t *testing.T) {
	r := NewRegistry()
	r.Register(TempSensorParser())
	r.Register(WaterMeterParser())
	if _, err := r.Validate(model.IngestFrame{DeviceType: "nope"}); err == nil {
		t.Fatal("expected error for unsupported type")
	}
}

func TestRegistryInstancesKeepRegistrationsIsolated(t *testing.T) {
	first := NewRegistry()
	second := NewRegistry()
	first.Register(TempSensorParser())

	fields := map[string]string{"temperature": "25"}
	frame := model.IngestFrame{
		DeviceID:    "temp-isolation-1",
		DeviceType:  "temp_sensor_v1",
		SeqNo:       1,
		TimestampMS: 1700000000000,
		Fields:      fields,
		Format:      model.ContentTypeJSON,
	}
	frame.CRC = ComputeFieldsCRC(frame.DeviceType, frame.DeviceID, frame.SeqNo, frame.TimestampMS, fields)

	if _, err := first.Validate(frame); err != nil {
		t.Fatalf("registered parser rejected valid frame: %v", err)
	}
	if _, ok := second.Get(frame.DeviceType); ok {
		t.Fatalf("second registry unexpectedly contains %q", frame.DeviceType)
	}
	if types := second.Types(); len(types) != 0 {
		t.Fatalf("second registry types = %v, want empty", types)
	}
	_, err := second.Validate(frame)
	assertCode(t, err, "unsupported_device_type")
}

func TestComputeFieldsCRCDeterministic(t *testing.T) {
	fields := map[string]string{"b": "2", "a": "1", "c": "3"}
	c1 := ComputeFieldsCRC("t", "d", 1, 1, fields)
	c2 := ComputeFieldsCRC("t", "d", 1, 1, fields)
	if c1 != c2 {
		t.Fatalf("non-deterministic CRC: %d vs %d", c1, c2)
	}
}

func assertCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error with code %q, got nil", code)
	}
	ae, ok := err.(*model.APIError)
	if !ok {
		t.Fatalf("expected *model.APIError, got %T", err)
	}
	if ae.Code != code {
		t.Fatalf("code = %q, want %q", ae.Code, code)
	}
}

func encodeBinaryFrame(t *testing.T, deviceType, deviceID string, seqNo uint32, ts int64, crc uint32, fields map[string]string) []byte {
	t.Helper()
	j, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	buf := []byte{0xE7, 0x01, 0x01}
	buf = append(buf, byte(len(deviceType)))
	buf = append(buf, deviceType...)
	buf = append(buf, byte(len(deviceID)))
	buf = append(buf, deviceID...)
	buf = append(buf, byte(seqNo>>24), byte(seqNo>>16), byte(seqNo>>8), byte(seqNo))
	for i := 0; i < 8; i++ {
		buf = append(buf, byte(uint64(ts)>>(56-8*i)))
	}
	buf = append(buf, byte(crc>>24), byte(crc>>16), byte(crc>>8), byte(crc))
	buf = append(buf, byte(uint16(len(j))>>8), byte(uint16(len(j))))
	buf = append(buf, j...)
	return buf
}
