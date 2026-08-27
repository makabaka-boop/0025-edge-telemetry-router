package transport

import (
	"bytes"
	"encoding/json"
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

func newTestHandler(t *testing.T) *Handler {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	reg := parser.NewRegistry()
	reg.Register(parser.TempSensorParser())
	reg.Register(parser.WaterMeterParser())
	svc := service.NewService(reg, st, t.TempDir(), "", time.Minute)
	return NewHandler(svc)
}

func jsonFrameBody(deviceType, deviceID string, seqNo uint32, fields map[string]string) []byte {
	ts := time.Now().UnixMilli()
	crc := parser.ComputeFieldsCRC(deviceType, deviceID, seqNo, ts, fields)
	b, _ := json.Marshal(map[string]any{
		"device_id":    deviceID,
		"device_type":  deviceType,
		"seq_no":       seqNo,
		"timestamp_ms": ts,
		"crc":          crc,
		"fields":       fields,
	})
	return b
}

func doPost(t *testing.T, h *Handler, body []byte, ct string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ingest", bytes.NewReader(body))
	req.Header.Set("Content-Type", ct)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestIngestSuccess202(t *testing.T) {
	h := newTestHandler(t)
	rec := doPost(t, h, jsonFrameBody("temp_sensor_v1", "dev-1", 1, map[string]string{"temperature": "95"}), "application/json")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var res model.IngestResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if res.Status != model.FrameStateProcessed {
		t.Fatalf("status = %q", res.Status)
	}
}

func TestIngestDuplicate409(t *testing.T) {
	h := newTestHandler(t)
	body := jsonFrameBody("temp_sensor_v1", "dev-1", 1, map[string]string{"temperature": "95"})
	if rec := doPost(t, h, body, "application/json"); rec.Code != http.StatusAccepted {
		t.Fatalf("first = %d", rec.Code)
	}
	if rec := doPost(t, h, body, "application/json"); rec.Code != http.StatusConflict {
		t.Fatalf("second = %d", rec.Code)
	}
}

func TestIngestMalformed400(t *testing.T) {
	h := newTestHandler(t)
	rec := doPost(t, h, []byte(`{not json`), "application/json")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestIngestUnsupportedContentType400(t *testing.T) {
	h := newTestHandler(t)
	rec := doPost(t, h, []byte("x"), "text/plain")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestIngestBinary(t *testing.T) {
	h := newTestHandler(t)
	crc := parser.ComputeFieldsCRC("temp_sensor_v1", "dev-bin", 1, time.Now().UnixMilli(), map[string]string{"temperature": "95"})
	payload, _ := json.Marshal(map[string]string{"temperature": "95"})
	bin := buildBinary("temp_sensor_v1", "dev-bin", 1, time.Now().UnixMilli(), crc, payload)
	rec := doPost(t, h, bin, "application/octet-stream")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestEventsInvalidQuery400(t *testing.T) {
	h := newTestHandler(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/events?limit=abc", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestEventsQuery(t *testing.T) {
	h := newTestHandler(t)
	doPost(t, h, jsonFrameBody("temp_sensor_v1", "dev-1", 1, map[string]string{"temperature": "95"}), "application/json")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/events?device_id=dev-1", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var page struct {
		Items  []model.EventItem `json:"items"`
		Total  int64             `json:"total"`
		Limit  int               `json:"limit"`
		Offset int               `json:"offset"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if page.Total == 0 {
		t.Fatal("expected at least one event")
	}
}

func TestDeviceNotFound404(t *testing.T) {
	h := newTestHandler(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/devices/unknown", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestDeviceFound200(t *testing.T) {
	h := newTestHandler(t)
	doPost(t, h, jsonFrameBody("temp_sensor_v1", "dev-1", 1, map[string]string{"temperature": "95"}), "application/json")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/devices/dev-1", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestHealthz(t *testing.T) {
	h := newTestHandler(t)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body map[string]any
	json.Unmarshal(rec.Body.Bytes(), &body)
	if body["status"] != "ok" {
		t.Fatalf("body = %v", body)
	}
}

func buildBinary(deviceType, deviceID string, seqNo uint32, ts int64, crc uint32, payload []byte) []byte {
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
	buf = append(buf, byte(uint16(len(payload))>>8), byte(uint16(len(payload))))
	buf = append(buf, payload...)
	return buf
}

func TestUnifiedErrorBody(t *testing.T) {
	h := newTestHandler(t)
	rec := doPost(t, h, []byte(`garbage`), "application/json")
	var body model.APIError
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal error body: %v", err)
	}
	if body.Code == "" || body.Message == "" {
		t.Fatalf("incomplete error body: %+v", body)
	}
}
