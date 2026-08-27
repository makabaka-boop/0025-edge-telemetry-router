package parser

import (
	"time"

	"edgetelemetry/internal/model"
)

// Validator applies field-level checks shared by all parsers: device id,
// seq no, timestamp window and CRC. It is parameterized by an expiration
// window and the current time source for testability.
type Validator struct {
	ExpireWindow time.Duration
	Now          func() time.Time
}

// NewValidator builds a Validator with the default expiration window.
func NewValidator(expireWindow time.Duration) *Validator {
	return &Validator{
		ExpireWindow: expireWindow,
		Now:          time.Now,
	}
}

// CheckValidations returns an *APIError on the first failing check, or nil.
// It validates the device identifier, sequence number, timestamp window and
// recomputes the frame CRC from the normalized fields so that the checksum is
// verified independently of any parser-specific logic.
func (v *Validator) CheckValidations(f model.IngestFrame) error {
	if !model.IsSafeDeviceID(f.DeviceID) {
		return model.DeviceIDInvalid(f.DeviceID)
	}
	if f.SeqNo == 0 {
		return model.SeqNoInvalid("seq_no must be greater than zero")
	}
	nowMS := v.Now().UnixMilli()
	diff := nowMS - f.TimestampMS
	if diff < 0 {
		diff = -diff
	}
	if diff > v.ExpireWindow.Milliseconds() {
		return model.TimestampExpired("timestamp outside accept window")
	}
	expect := ComputeFieldsCRC(f.DeviceType, f.DeviceID, f.SeqNo, f.TimestampMS, NormalizeFields(f.Fields))
	if f.CRC != expect {
		return model.CRCInvalid("crc mismatch")
	}
	return nil
}
