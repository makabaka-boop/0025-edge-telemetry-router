package transport

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"edgetelemetry/internal/model"
	"edgetelemetry/internal/parser"
	"edgetelemetry/internal/service"
	"edgetelemetry/internal/store"
)

// TestIntegrationFullFlow stands up an httptest server on a temporary SQLite
// database and drives the full ingest -> query pipeline over real HTTP.
func TestIntegrationFullFlow(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	reg := parser.NewRegistry()
	reg.Register(parser.TempSensorParser())
	reg.Register(parser.WaterMeterParser())
	svc := service.NewService(reg, st, t.TempDir(), "", time.Minute)
	h := NewHandler(svc)

	srv := httptest.NewServer(h)
	defer srv.Close()

	// Ingest a temperature alert.
	fields := map[string]string{"temperature": "95"}
	ts := time.Now().UnixMilli()
	crc := parser.ComputeFieldsCRC("temp_sensor_v1", "itg-dev", 1, ts, fields)
	body, _ := json.Marshal(map[string]any{
		"device_id":    "itg-dev",
		"device_type":  "temp_sensor_v1",
		"seq_no":       1,
		"timestamp_ms": ts,
		"crc":          crc,
		"fields":       fields,
	})

	resp, err := http.Post(srv.URL+"/api/v1/ingest", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	if resp.StatusCode != http.StatusAccepted {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d body = %s", resp.StatusCode, string(b))
	}
	resp.Body.Close()

	// Query events.
	evResp, err := http.Get(srv.URL + "/api/v1/events?device_id=itg-dev")
	if err != nil {
		t.Fatalf("get events: %v", err)
	}
	defer evResp.Body.Close()
	var page struct {
		Items []model.EventItem `json:"items"`
		Total int64             `json:"total"`
	}
	if err := json.NewDecoder(evResp.Body).Decode(&page); err != nil {
		t.Fatalf("decode events: %v", err)
	}
	if page.Total == 0 {
		t.Fatal("expected at least one event")
	}

	// Query device.
	devResp, err := http.Get(srv.URL + "/api/v1/devices/itg-dev")
	if err != nil {
		t.Fatalf("get device: %v", err)
	}
	defer devResp.Body.Close()
	var dev struct {
		DeviceID string `json:"device_id"`
		State    string `json:"state"`
	}
	if err := json.NewDecoder(devResp.Body).Decode(&dev); err != nil {
		t.Fatalf("decode device: %v", err)
	}
	if dev.State != model.DeviceStateWarning {
		t.Fatalf("state = %q, want warning", dev.State)
	}
}
