package admin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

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
	ownerID, err := st.CreateAdmin("owner", "$2a$04$dummyhashdummyhashdummyhashdummyhashdummyhashdummyha", "owner", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	tok, _, err := store.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	_, csrf, err := st.CreateAdminSession(tok, ownerID, "127.0.0.1", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	plat := kernel.For("mock", "br-lan", "192.168.1.1/24", cfg.Network.AdminMACs, nil, false, 8080)
	eng := engine.New(st, plat, cfg, nil)
	eng.SetConfigPath(cfgPath)
	srv := NewServer(cfg, eng)
	handler := srv.Handler()

	doReq := func(method, target, body, remote string) *httptest.ResponseRecorder {
		var r *http.Request
		if body != "" {
			r = httptest.NewRequest(method, target, bytes.NewBufferString(body))
			r.Header.Set("Content-Type", "application/json")
		} else {
			r = httptest.NewRequest(method, target, nil)
			if method != http.MethodGet {
				r.Header.Set("Content-Type", "application/json")
			}
		}
		if method != http.MethodGet {
			r.Header.Set("X-CSRF-Token", csrf)
		}
		r.Host = "10.0.0.2"
		r.RemoteAddr = remote
		r.AddCookie(&http.Cookie{Name: "bago_admin", Value: tok})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		return rec
	}

	// GET through full HTTP dispatcher returns initial list and current loopback mock MAC
	rec := doReq(http.MethodGet, "/admin/api/v1/admin-macs", "", "127.0.0.1:50000")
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
	rec = doReq(http.MethodPost, "/admin/api/v1/admin-macs", `{"mac":"not-a-mac"}`, "127.0.0.1:50000")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid MAC, got %d: %s", rec.Code, rec.Body.String())
	}

	// POST valid MAC with dashes + uppercase -> normalized and saved
	rec = doReq(http.MethodPost, "/admin/api/v1/admin-macs", `{"mac":"AA-BB-CC-DD-EE-02"}`, "127.0.0.1:50000")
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
	rec = doReq(http.MethodDelete, "/admin/api/v1/admin-macs/02:00:7f:00:00:01", "", "127.0.0.1:50000")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 removing current device, got %d: %s", rec.Code, rec.Body.String())
	}

	// DELETE other device (URL-encoded colons like browser) -> succeeds
	rec = doReq(http.MethodDelete, "/admin/api/v1/admin-macs/aa%3Abb%3Acc%3Add%3Aee%3A02", "", "127.0.0.1:50000")
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE other MAC failed %d: %s", rec.Code, rec.Body.String())
	}

	// DELETE last remaining MAC -> blocked (even from another IP)
	rec = doReq(http.MethodDelete, "/admin/api/v1/admin-macs/02:00:7f:00:00:01", "", "192.168.1.99:50000")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 removing last MAC, got %d: %s", rec.Code, rec.Body.String())
	}
}
