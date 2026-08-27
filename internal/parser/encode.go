package parser

import (
	"encoding/binary"
	"encoding/json"
	"fmt"

	"edgetelemetry/internal/model"
)

// EncodeFrameJSON serializes an ingest frame into the JSON wire format with a
// freshly computed CRC. It returns the encoded body bytes. Callers use this to
// produce well-formed requests without hand-computing the checksum.
func EncodeFrameJSON(deviceType, deviceID string, seqNo uint32, timestampMS int64, fields map[string]string) ([]byte, error) {
	crc := ComputeFieldsCRC(deviceType, deviceID, seqNo, timestampMS, fields)
	payload := map[string]any{
		"device_id":    deviceID,
		"device_type":  deviceType,
		"seq_no":       seqNo,
		"timestamp_ms": timestampMS,
		"crc":          crc,
		"fields":       fields,
	}
	return json.Marshal(payload)
}

// EncodeFrameBinary serializes an ingest frame into the compact binary wire
// format documented in the project spec. The field payload is JSON-marshalled
// and the CRC-32 is computed over the canonical field encoding.
func EncodeFrameBinary(deviceType, deviceID string, seqNo uint32, timestampMS int64, fields map[string]string) ([]byte, error) {
	crc := ComputeFieldsCRC(deviceType, deviceID, seqNo, timestampMS, fields)
	fieldJSON, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("marshal fields: %w", err)
	}

	buf := make([]byte, 0, 32+len(deviceType)+len(deviceID)+len(fieldJSON))
	magic := uint16(model.BinaryMagicNumber)
	buf = append(buf, byte(magic>>8), byte(magic&0xff))
	buf = append(buf, model.BinaryVersion)
	buf = append(buf, byte(len(deviceType)))
	buf = append(buf, deviceType...)
	buf = append(buf, byte(len(deviceID)))
	buf = append(buf, deviceID...)

	var tmp [8]byte
	binary.BigEndian.PutUint32(tmp[0:4], seqNo)
	buf = append(buf, tmp[0:4]...)
	binary.BigEndian.PutUint64(tmp[0:8], uint64(timestampMS))
	buf = append(buf, tmp[0:8]...)
	binary.BigEndian.PutUint32(tmp[0:4], crc)
	buf = append(buf, tmp[0:4]...)
	binary.BigEndian.PutUint16(tmp[0:2], uint16(len(fieldJSON)))
	buf = append(buf, tmp[0:2]...)
	buf = append(buf, fieldJSON...)
	return buf, nil
}
