package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"edgetelemetry/internal/model"
)

// ErrDeviceNotFound is returned when a device ID has no persisted row.
var ErrDeviceNotFound = errors.New("device not found")

// UpsertDevice inserts a new device or updates an existing one within the
// provided transaction. It returns the device state after the write.
func (s *Store) UpsertDevice(tx *sql.Tx, d *model.Device) error {
	fieldsJSON, err := json.Marshal(d.LastFields)
	if err != nil {
		return fmt.Errorf("marshal last fields: %w", err)
	}
	now := NowMS()
	if d.CreatedAtMS == 0 {
		d.CreatedAtMS = now
	}
	d.UpdatedAtMS = now
	if d.FirstSeenAtMS == 0 {
		d.FirstSeenAtMS = d.LastSeenAtMS
	}
	if d.LastSeenAtMS == 0 {
		d.LastSeenAtMS = now
	}
	_, err = tx.Exec(`
		INSERT INTO devices (device_id, device_type, device_name, firmware_version, state,
			last_seen_at_ms, first_seen_at_ms, created_at_ms, updated_at_ms, last_fields_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(device_id) DO UPDATE SET
			device_type=excluded.device_type,
			firmware_version=excluded.firmware_version,
			state=excluded.state,
			last_seen_at_ms=excluded.last_seen_at_ms,
			updated_at_ms=excluded.updated_at_ms,
			last_fields_json=excluded.last_fields_json`,
		d.DeviceID, d.DeviceType, d.DeviceName, d.FirmwareVersion, d.State,
		d.LastSeenAtMS, d.FirstSeenAtMS, d.CreatedAtMS, d.UpdatedAtMS, string(fieldsJSON),
	)
	if err != nil {
		return fmt.Errorf("upsert device: %w", err)
	}
	return nil
}

// GetDevice reads a single device by ID.
func (s *Store) GetDevice(id string) (*model.Device, error) {
	row := s.db.QueryRow(`
		SELECT device_id, device_type, device_name, firmware_version, state,
			last_seen_at_ms, first_seen_at_ms, created_at_ms, updated_at_ms, last_fields_json
		FROM devices WHERE device_id = ?`, id)
	d := &model.Device{}
	var fieldsJSON string
	err := row.Scan(&d.DeviceID, &d.DeviceType, &d.DeviceName, &d.FirmwareVersion,
		&d.State, &d.LastSeenAtMS, &d.FirstSeenAtMS, &d.CreatedAtMS, &d.UpdatedAtMS, &fieldsJSON)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrDeviceNotFound
		}
		return nil, fmt.Errorf("scan device: %w", err)
	}
	if err := json.Unmarshal([]byte(fieldsJSON), &d.LastFields); err != nil {
		return nil, fmt.Errorf("unmarshal last fields: %w", err)
	}
	if d.LastFields == nil {
		d.LastFields = map[string]string{}
	}
	return d, nil
}

// UpdateDeviceState updates only the state and seen timestamp of a device.
func (s *Store) UpdateDeviceState(id, state string, lastSeenAtMS int64) error {
	_, err := s.db.Exec(`UPDATE devices SET state = ?, last_seen_at_ms = ?, updated_at_ms = ? WHERE device_id = ?`,
		state, lastSeenAtMS, NowMS(), id)
	return err
}

// ListStaleDevices returns devices whose last_seen_at_ms is older than the
// provided threshold and that are not already offline.
func (s *Store) ListStaleDevices(cutoffMS int64) ([]model.Device, error) {
	rows, err := s.db.Query(`
		SELECT device_id, device_type, device_name, firmware_version, state,
			last_seen_at_ms, first_seen_at_ms, created_at_ms, updated_at_ms, last_fields_json
		FROM devices WHERE state != ? AND last_seen_at_ms < ?`,
		model.DeviceStateOffline, cutoffMS)
	if err != nil {
		return nil, fmt.Errorf("query stale devices: %w", err)
	}
	defer rows.Close()
	var out []model.Device
	for rows.Next() {
		d := model.Device{}
		var fieldsJSON string
		if err := rows.Scan(&d.DeviceID, &d.DeviceType, &d.DeviceName, &d.FirmwareVersion,
			&d.State, &d.LastSeenAtMS, &d.FirstSeenAtMS, &d.CreatedAtMS, &d.UpdatedAtMS, &fieldsJSON); err != nil {
			return nil, fmt.Errorf("scan stale device: %w", err)
		}
		if err := json.Unmarshal([]byte(fieldsJSON), &d.LastFields); err != nil {
			d.LastFields = map[string]string{}
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
