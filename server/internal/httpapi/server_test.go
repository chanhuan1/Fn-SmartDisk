package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"smartdisk/internal/collector"
	"smartdisk/internal/config"
	"smartdisk/internal/model"
)

type stubDiskSource struct {
	setNoteFunc func(ctx context.Context, id, note string) (*model.Disk, error)
	offlineFunc func(ctx context.Context, id string, confirmRaid, confirmBusyIO bool, steps collector.StepFunc) (*collector.PowerResult, error)
	wakeFunc    func(ctx context.Context, id string, steps collector.StepFunc) (*collector.PowerResult, error)
}

func (s stubDiskSource) ListDisks(context.Context) ([]model.Disk, error)      { return nil, nil }
func (s stubDiskSource) OverviewJSON(context.Context) ([]byte, bool)          { return nil, false }
func (s stubDiskSource) RefreshDisks(context.Context) ([]model.Disk, error)   { return nil, nil }
func (s stubDiskSource) GetDisk(context.Context, string) (*model.Disk, error) { return nil, nil }
func (s stubDiskSource) RefreshDisk(context.Context, string) (*model.Disk, error) {
	return nil, nil
}
func (s stubDiskSource) Topology(context.Context) ([]*model.StorageNode, error) { return nil, nil }
func (s stubDiskSource) SleepDisk(context.Context, string) (*collector.PowerResult, error) {
	return nil, nil
}
func (s stubDiskSource) OfflineDisk(context.Context, string, bool, bool) (*collector.PowerResult, error) {
	return nil, nil
}
func (s stubDiskSource) WakeDisk(context.Context, string) (*collector.PowerResult, error) {
	return nil, nil
}
func (s stubDiskSource) OfflineDiskStream(ctx context.Context, id string, cr, cb bool, steps collector.StepFunc) (*collector.PowerResult, error) {
	if s.offlineFunc != nil {
		return s.offlineFunc(ctx, id, cr, cb, steps)
	}
	return nil, nil
}
func (s stubDiskSource) WakeDiskStream(ctx context.Context, id string, steps collector.StepFunc) (*collector.PowerResult, error) {
	if s.wakeFunc != nil {
		return s.wakeFunc(ctx, id, steps)
	}
	return nil, nil
}
func (s stubDiskSource) PowerLog(context.Context, int) ([]model.PowerEvent, error) { return nil, nil }
func (s stubDiskSource) ClearPowerLog(context.Context) error                       { return nil }
func (s stubDiskSource) SetNote(ctx context.Context, id, note string) (*model.Disk, error) {
	if s.setNoteFunc != nil {
		return s.setNoteFunc(ctx, id, note)
	}
	return &model.Disk{ID: id, UserNote: note}, nil
}

func TestRefreshRejectsGET(t *testing.T) {
	s := &Server{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/disks/refresh", nil)
	s.handleRefresh(rec, req)
	if rec.Code != 405 {
		t.Fatalf("GET /api/disks/refresh status=%d, want 405", rec.Code)
	}
}

func TestReadEndpointsRejectWrongMethods(t *testing.T) {
	s := &Server{}
	tests := []struct {
		name string
		call func(http.ResponseWriter, *http.Request)
		path string
	}{
		{"health", s.handleHealth, "/api/health"},
		{"topology", s.handleTopology, "/api/topology"},
		{"power log", s.handlePowerLog, "/api/power/log"},
		{"disk detail", s.handleDiskByID, "/api/disks/sda"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", tt.path, nil)
			tt.call(rec, req)
			if rec.Code != 405 {
				t.Fatalf("status=%d want 405", rec.Code)
			}
		})
	}
}

func TestNoteBodyLimit(t *testing.T) {
	s := &Server{}
	body := strings.NewReader(`{"note":"` + strings.Repeat("x", 5000) + `"}`)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/disks/sda/note", body)
	s.handleSetNote(rec, req, "sda")
	if rec.Code != 400 {
		t.Fatalf("status=%d want 400", rec.Code)
	}
}

func TestDiskUnknownNestedResourceRejected(t *testing.T) {
	s := &Server{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/disks/sda/a/b", nil)
	s.handleDiskByID(rec, req)
	if rec.Code != 404 {
		t.Fatalf("status=%d want 404", rec.Code)
	}
}

func TestGatewayAPIRequiresAdminHeaders(t *testing.T) {
	cfg := config.Config{
		GatewaySocket: "app.sock",
		GatewayPrefix: "/app/SmartDisk",
	}
	h := New(cfg, nil, nil, false).Handler()

	req := httptest.NewRequest("GET", "/app/SmartDisk/api/health", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("missing headers status=%d want 403", rec.Code)
	}

	req = httptest.NewRequest("GET", "/app/SmartDisk/api/health", nil)
	req.Header.Set("X-Trim-Userid", "1000")
	req.Header.Set("X-Trim-Isadmin", "false")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin status=%d want 403", rec.Code)
	}

	req = httptest.NewRequest("GET", "/app/SmartDisk/api/health", nil)
	req.Header.Set("X-Trim-Userid", "1000")
	req.Header.Set("X-Trim-Isadmin", "true")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin status=%d want 200", rec.Code)
	}
}

func TestDevelopmentAPIAllowsRequestWithoutGatewayHeaders(t *testing.T) {
	h := New(config.Config{}, nil, nil, true).Handler()
	req := httptest.NewRequest("GET", "/api/health", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("development health status=%d want 200", rec.Code)
	}
}

func TestGatewayCaseInsensitivePrefixAndSecurityHeadersOn403(t *testing.T) {
	cfg := config.Config{
		GatewaySocket: "app.sock",
		GatewayPrefix: "/app/SmartDisk",
	}
	h := New(cfg, nil, nil, false).Handler()

	// Lowercase prefix without admin headers must still be blocked with 403 + security headers.
	req := httptest.NewRequest("GET", "/app/smartdisk/api/health", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("lowercase prefix missing headers status=%d want 403", rec.Code)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("403 missing security headers: %v", rec.Header())
	}

	// Lowercase prefix with valid admin headers must succeed.
	req = httptest.NewRequest("GET", "/app/smartdisk/api/health", nil)
	req.Header.Set("X-Trim-Userid", "1000")
	req.Header.Set("X-Trim-Isadmin", "true")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("lowercase prefix admin status=%d want 200", rec.Code)
	}
}

func TestNoteLimitCountsRunesNotUTF8Bytes(t *testing.T) {
	s := New(config.Config{}, stubDiskSource{}, nil, false)
	// 201 Chinese runes must be rejected.
	over := strings.NewReader(`{"note":"` + strings.Repeat("盘", 201) + `"}`)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/disks/sda/note", over)
	s.handleSetNote(rec, req, "sda")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("201 runes status=%d want 400", rec.Code)
	}
	// 100 Chinese runes (300 UTF-8 bytes) must be accepted.
	okBody := strings.NewReader(`{"note":"` + strings.Repeat("盘", 100) + `"}`)
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest("POST", "/api/disks/sda/note", okBody)
	s.handleSetNote(rec2, req2, "sda")
	if rec2.Code != http.StatusOK {
		t.Fatalf("100 Chinese runes status=%d want 200; body=%s", rec2.Code, rec2.Body.String())
	}
}

func TestPowerStreamEmitsStructuredErrKind(t *testing.T) {
	src := stubDiskSource{
		offlineFunc: func(context.Context, string, bool, bool, collector.StepFunc) (*collector.PowerResult, error) {
			return nil, collector.ErrDiskBusy
		},
	}
	s := New(config.Config{}, src, nil, false)
	req := httptest.NewRequest("POST", "/api/disks/sda/offline", strings.NewReader(`{}`))
	req.Header.Set("Accept", "text/event-stream")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("SSE status=%d want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"errKind":"disk_busy"`) {
		t.Fatalf("SSE payload missing structured errKind: %s", rec.Body.String())
	}
}

func TestPowerStreamWakeWarnPayload(t *testing.T) {
	src := stubDiskSource{
		wakeFunc: func(context.Context, string, collector.StepFunc) (*collector.PowerResult, error) {
			return &collector.PowerResult{OK: true, Warn: true, Message: "sdb 已唤醒上线；提示：以下原有存储空间暂未回挂: /vol6"}, nil
		},
	}
	s := New(config.Config{}, src, nil, false)
	req := httptest.NewRequest("POST", "/api/disks/sdb/wake", strings.NewReader(`{}`))
	req.Header.Set("Accept", "text/event-stream")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"ok":true`) || !strings.Contains(body, `"warn":true`) || !strings.Contains(body, "已唤醒上线") {
		t.Fatalf("SSE wake warn payload missing: status=%d body=%s", rec.Code, body)
	}
}
