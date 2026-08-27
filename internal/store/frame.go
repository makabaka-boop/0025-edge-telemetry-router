package store

import (
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"

	"edgetelemetry/internal/model"
)

// ErrDuplicateSequence is returned when the dedupe key already exists.
var ErrDuplicateSequence = errors.New("duplicate sequence")

// PersistFrame is the single transactional write path. It inserts the ingress
// frame, records field changes, and upserts the device. Returns the frame ID.
func (s *Store) PersistFrame(f model.IngestFrame, parserName, displayName, firmware string,
	state string, changes []model.FieldChange) (int64, error) {

	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	dedupeKey := f.DeviceID + ":" + fmt.Sprintf("%d", f.SeqNo)
	payloadRaw := base64.StdEncoding.EncodeToString(f.RawPayload)
	now := NowMS()

	res, err := tx.Exec(`
		INSERT INTO ingest_frames (device_id, seq_no, timestamp_ms, received_at_ms,
			frame_format, payload_raw, parser_name, crc_valid, state, error_code, error_message, dedupe_key)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.DeviceID, f.SeqNo, f.TimestampMS, now, f.Format, payloadRaw, parserName,
		1, state, "", "", dedupeKey)
	if err != nil {
		if isUniqueViolation(err) {
			return 0, ErrDuplicateSequence
		}
		return 0, fmt.Errorf("insert frame: %w", err)
	}
	frameID, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("frame last insert id: %w", err)
	}

	for _, c := range changes {
		if _, err := tx.Exec(`
			INSERT INTO frame_field_changes (frame_id, device_id, field_name, old_value, new_value, changed_at_ms, source)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			frameID, f.DeviceID, c.FieldName, c.OldValue, c.NewValue, now, c.Source); err != nil {
			return 0, fmt.Errorf("insert field change: %w", err)
		}
	}

	d, err := s.GetDevice(f.DeviceID)
	if err != nil && !errors.Is(err, ErrDeviceNotFound) {
		return 0, fmt.Errorf("read existing device: %w", err)
	}
	if d == nil {
		d = &model.Device{
			DeviceID:        f.DeviceID,
			DeviceType:      f.DeviceType,
			DeviceName:      displayName,
			FirmwareVersion: firmware,
			State:           model.DeviceStateNormal,
			LastSeenAtMS:    now,
			LastFields:      map[string]string{},
		}
	}
	d.DeviceName = displayName
	d.FirmwareVersion = firmware
	d.LastSeenAtMS = now
	d.LastFields = f.Fields
	if err := s.UpsertDevice(tx, d); err != nil {
		return 0, fmt.Errorf("upsert device: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit tx: %w", err)
	}
	return frameID, nil
}

// RejectFrame records a rejected frame (no dedupe constraint beyond uniqueness
// of the dedupe key). It is used for frames that fail validation.
func (s *Store) RejectFrame(f model.IngestFrame, parserName, errCode, errMsg string) error {
	dedupeKey := f.DeviceID + ":" + fmt.Sprintf("%d", f.SeqNo)
	payloadRaw := base64.StdEncoding.EncodeToString(f.RawPayload)
	_, err := s.db.Exec(`
		INSERT INTO ingest_frames (device_id, seq_no, timestamp_ms, received_at_ms,
			frame_format, payload_raw, parser_name, crc_valid, state, error_code, error_message, dedupe_key)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.DeviceID, f.SeqNo, f.TimestampMS, NowMS(), f.Format, payloadRaw, parserName,
		0, model.FrameStateRejected, errCode, errMsg, dedupeKey)
	if err != nil && isUniqueViolation(err) {
		return ErrDuplicateSequence
	}
	return err
}

// FrameExists reports whether a frame with the given device_id and seq_no has
// already been persisted, enabling the service layer to return a clean 409
// duplicate error before attempting any additional work.
func (s *Store) FrameExists(deviceID string, seqNo uint32) (bool, error) {
	var one int
	err := s.db.QueryRow(
		`SELECT 1 FROM ingest_frames WHERE device_id = ? AND seq_no = ? LIMIT 1`,
		deviceID, seqNo,
	).Scan(&one)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return false, fmt.Errorf("check frame existence: %w", err)
}

// CountFrames returns the total number of persisted frames (for tests).
func (s *Store) CountFrames() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM ingest_frames`).Scan(&n)
	return n, err
}

// CountFieldChanges returns the number of field change rows (for tests).
func (s *Store) CountFieldChanges() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM frame_field_changes`).Scan(&n)
	return n, err
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return containsAny(s, "UNIQUE constraint failed", "constraint failed")
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if len(sub) > 0 && containsSub(s, sub) {
			return true
		}
	}
	return false
}

func containsSub(s, sub string) bool {
	return len(s) >= len(sub) && indexOf(s, sub) >= 0
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
