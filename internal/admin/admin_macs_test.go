package admin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"bago/internal/config"
	"bago/internal/engine"
	"bago/internal/kernel"
	"bago/internal/store"
)

func TestAdminMACsLifecycleAndGuards(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "node.json")
	cfg := config.Default()
	cfg.Platform = "mock"
	cfg.AdminTLS = false
	cfg.DataDir = filepath.Join(dir, "data")
	cfg.Network.AdminMACs = []string{"02:00:7f:00:00:01"}
	if err := cfg.Save(cfgPath); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	plat := kernel.For("mock", "br-lan", "192.168.1.1/24", cfg.Network.AdminMACs, nil, false, 8080)
	eng := engine.New(st, plat, cfg, nil)
	eng.SetConfigPath(cfgPath)
	srv := NewServer(cfg, eng)

	// GET returns initial list and current loopback mock MAC
	req := httptest.NewRequest(http.MethodGet, "/admin/api/v1/admin-macs", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	srv.adminMACsGet(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status %d: %s", rec.Code, rec.Body.String())
	}
	var got struct {
		MACs       []string `json:"macs"`
		CurrentMAC string   `json:"current_mac"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.MACs) != 1 || got.CurrentMAC != "02:00:7f:00:00:01" {
		t.Fatalf("unexpected GET payload: %+v", got)
	}

	// POST invalid MAC -> 400
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/admin/api/v1/admin-macs", bytes.NewBufferString(`{"mac":"not-a-mac"}`))
	srv.adminMACsAdd(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid MAC, got %d", rec.Code)
	}

	// POST valid MAC with dashes + uppercase -> normalized and saved
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/admin/api/v1/admin-macs", bytes.NewBufferString(`{"mac":"AA-BB-CC-DD-EE-02"}`))
	srv.adminMACsAdd(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST status %d: %s", rec.Code, rec.Body.String())
	}

	reloaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Network.AdminMACs) != 2 || reloaded.Network.AdminMACs[1] != "aa:bb:cc:dd:ee:02" {
		t.Fatalf("unexpected persisted MACs: %v", reloaded.Network.AdminMACs)
	}

	// DELETE current device -> blocked
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/admin/api/v1/admin-macs/02:00:7f:00:00:01", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	srv.adminMACsDelete(rec, req, "02:00:7f:00:00:01")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 removing current device, got %d: %s", rec.Code, rec.Body.String())
	}

	// DELETE other device -> succeeds
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/admin/api/v1/admin-macs/aa:bb:cc:dd:ee:02", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	srv.adminMACsDelete(rec, req, "aa:bb:cc:dd:ee:02")
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE other MAC failed %d: %s", rec.Code, rec.Body.String())
	}

	// DELETE last remaining MAC -> blocked (even from another IP)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/admin/api/v1/admin-macs/02:00:7f:00:00:01", nil)
	req.RemoteAddr = "192.168.1.99:50000"
	srv.adminMACsDelete(rec, req, "02:00:7f:00:00:01")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 removing last MAC, got %d: %s", rec.Code, rec.Body.String())
	}
}
