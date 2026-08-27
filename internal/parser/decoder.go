package parser

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"edgetelemetry/internal/model"
)

// ErrMalformed indicates the frame bytes could not be decoded.
var ErrMalformed = errors.New("malformed frame")

// DecodeResult couples an IngestFrame with the original raw payload bytes.
type DecodeResult struct {
	Frame      model.IngestFrame
	RawPayload []byte
}

// ReadResult contains the outcome of an asynchronous body read.
type ReadResult struct {
	Body []byte
	Err  error
}

// DecodeJSON parses an application/json ingest body into a frame.
func DecodeJSON(body []byte) (*DecodeResult, error) {
	var raw struct {
		DeviceID    string            `json:"device_id"`
		DeviceType  string            `json:"device_type"`
		SeqNo       uint32            `json:"seq_no"`
		TimestampMS int64             `json:"timestamp_ms"`
		CRC         uint32            `json:"crc"`
		Fields      map[string]string `json:"fields"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, ErrMalformed
	}
	return &DecodeResult{
		Frame: model.IngestFrame{
			DeviceID:    raw.DeviceID,
			DeviceType:  raw.DeviceType,
			SeqNo:       raw.SeqNo,
			TimestampMS: raw.TimestampMS,
			CRC:         raw.CRC,
			Fields:      raw.Fields,
			Format:      model.ContentTypeJSON,
		},
		RawPayload: body,
	}, nil
}

// DecodeBinary parses a compact binary frame using the documented layout:
// magic(2) version(1) typeLen(1) type typeIDLen(1) id seq(4) ts(8) crc(4)
// payloadLen(2) payload.
func DecodeBinary(data []byte) (*DecodeResult, error) {
	if len(data) < 3 {
		return nil, ErrMalformed
	}
	magic := binary.BigEndian.Uint16(data[0:2])
	if magic != model.BinaryMagicNumber {
		return nil, ErrMalformed
	}
	if data[2] != model.BinaryVersion {
		return nil, ErrMalformed
	}
	off := 3
	if off+1 > len(data) {
		return nil, ErrMalformed
	}
	typeLen := int(data[off])
	off++
	if off+typeLen > len(data) {
		return nil, ErrMalformed
	}
	deviceType := string(data[off : off+typeLen])
	off += typeLen

	if off+1 > len(data) {
		return nil, ErrMalformed
	}
	idLen := int(data[off])
	off++
	if off+idLen > len(data) {
		return nil, ErrMalformed
	}
	deviceID := string(data[off : off+idLen])
	off += idLen

	if off+4+8+4+2 > len(data) {
		return nil, ErrMalformed
	}
	seqNo := binary.BigEndian.Uint32(data[off : off+4])
	off += 4
	timestampMS := int64(binary.BigEndian.Uint64(data[off : off+8]))
	off += 8
	crc := binary.BigEndian.Uint32(data[off : off+4])
	off += 4
	payloadLen := int(binary.BigEndian.Uint16(data[off : off+2]))
	off += 2
	if off+payloadLen > len(data) {
		return nil, ErrMalformed
	}
	payload := data[off : off+payloadLen]

	fields := map[string]string{}
	if payloadLen > 0 {
		if err := json.Unmarshal(payload, &fields); err != nil {
			return nil, ErrMalformed
		}
	}

	return &DecodeResult{
		Frame: model.IngestFrame{
			DeviceID:    deviceID,
			DeviceType:  deviceType,
			SeqNo:       seqNo,
			TimestampMS: timestampMS,
			CRC:         crc,
			Fields:      fields,
			Format:      model.ContentTypeBinary,
		},
		RawPayload: data,
	}, nil
}

// ReadAll limited reader helper for transport decoding.
func ReadAll(r io.Reader, limit int64) ([]byte, error) {
	lr := io.LimitReader(r, limit+1)
	b, err := io.ReadAll(lr)
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("body too large")
	}
	return b, nil
}

// ReadAllContext reads a limited body asynchronously and reports its result.
func ReadAllContext(ctx context.Context, r io.Reader, limit int64) <-chan ReadResult {
	result := make(chan ReadResult, 1)
	go func() {
		body, err := ReadAll(r, limit)
		if ctxErr := ctx.Err(); ctxErr != nil {
			body = nil
			err = ctxErr
		}
		result <- ReadResult{Body: body, Err: err}
		close(result)
	}()
	return result
}
