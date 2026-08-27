package store

import (
	"fmt"
	"strings"

	"edgetelemetry/internal/model"
)

// EventFilter narrows event queries by optional fields.
type EventFilter struct {
	DeviceID string
	Severity string
	RuleName string
	FromMS   int64
	ToMS     int64
	Limit    int
	Offset   int
}

// EventPage is a query result with pagination metadata.
type EventPage struct {
	Items  []model.EventItem `json:"items"`
	Total  int64             `json:"total"`
	Limit  int               `json:"limit"`
	Offset int               `json:"offset"`
}

// InsertEvent stores a freshly created event and returns its ID.
func (s *Store) InsertEvent(e *model.Event) (int64, error) {
	res, err := s.db.Exec(`
		INSERT INTO events (device_id, rule_name, rule_type, severity, hit_value, occurred_at_ms, created_at_ms, status, routed_stream)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.DeviceID, e.RuleName, e.RuleType, e.Severity, e.HitValue, e.OccurredAtMS,
		NowMS(), e.Status, e.RoutedStream)
	if err != nil {
		return 0, fmt.Errorf("insert event: %w", err)
	}
	return res.LastInsertId()
}

// UpdateEventStatus updates an event's routing status and stream name.
func (s *Store) UpdateEventStatus(id int64, status, stream string) error {
	_, err := s.db.Exec(`UPDATE events SET status = ?, routed_stream = ? WHERE id = ?`,
		status, stream, id)
	return err
}

// InsertRouteLog records a routing attempt.
func (s *Store) InsertRouteLog(l *model.RouteLog) error {
	_, err := s.db.Exec(`
		INSERT INTO event_route_logs (event_id, stream_name, severity, routed_at_ms, success, error_message)
		VALUES (?, ?, ?, ?, ?, ?)`,
		l.EventID, l.StreamName, l.Severity, l.RoutedAtMS, boolToInt(l.Success), l.ErrorMessage)
	return err
}

// QueryEvents returns a page of events matching the filter.
func (s *Store) QueryEvents(f EventFilter) (*EventPage, error) {
	where := []string{"1=1"}
	args := []any{}
	if f.DeviceID != "" {
		where = append(where, "device_id = ?")
		args = append(args, f.DeviceID)
	}
	if f.Severity != "" {
		where = append(where, "severity = ?")
		args = append(args, f.Severity)
	}
	if f.RuleName != "" {
		where = append(where, "rule_name = ?")
		args = append(args, f.RuleName)
	}
	if f.FromMS > 0 {
		where = append(where, "occurred_at_ms >= ?")
		args = append(args, f.FromMS)
	}
	if f.ToMS > 0 {
		where = append(where, "occurred_at_ms <= ?")
		args = append(args, f.ToMS)
	}
	cond := strings.Join(where, " AND ")

	var total int64
	if err := s.db.QueryRow("SELECT COUNT(*) FROM events WHERE "+cond, args...).Scan(&total); err != nil {
		return nil, fmt.Errorf("count events: %w", err)
	}

	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	query := `SELECT id, device_id, rule_name, rule_type, severity, hit_value, occurred_at_ms, created_at_ms, status, routed_stream
		FROM events WHERE ` + cond + ` ORDER BY id DESC LIMIT ? OFFSET ?`
	qargs := append(append([]any{}, args...), limit, f.Offset)
	rows, err := s.db.Query(query, qargs...)
	if err != nil {
		return nil, fmt.Errorf("query events: %w", err)
	}
	defer rows.Close()

	items := []model.EventItem{}
	for rows.Next() {
		var it model.EventItem
		if err := rows.Scan(&it.ID, &it.DeviceID, &it.RuleName, &it.RuleType, &it.Severity,
			&it.HitValue, &it.OccurredAtMS, &it.CreatedAtMS, &it.Status, &it.RoutedStream); err != nil {
			return nil, fmt.Errorf("scan event: %w", err)
		}
		items = append(items, it)
	}
	return &EventPage{Items: items, Total: total, Limit: limit, Offset: f.Offset}, rows.Err()
}

// CountRouteLogs returns the number of route log rows (for tests).
func (s *Store) CountRouteLogs() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM event_route_logs`).Scan(&n)
	return n, err
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
