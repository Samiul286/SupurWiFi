package admin

import (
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

func TestDeleteCustomerSoftDeletesAndRejectsOperator(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Platform = "mock"
	cfg.AdminTLS = false
	cfg.DataDir = filepath.Join(dir, "data")
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()

	ownerID, err := st.CreateAdmin("owner", "$2a$04$dummyhashdummyhashdummyhashdummyhashdummyhashdummyha", "owner", now)
	if err != nil {
		t.Fatal(err)
	}
	ownerTok, _, _ := store.NewToken()
	_, ownerCSRF, _ := st.CreateAdminSession(ownerTok, ownerID, "127.0.0.1", now)

	opID, err := st.CreateAdmin("op", "$2a$04$dummyhashdummyhashdummyhashdummyhashdummyhashdummyha", "operator", now)
	if err != nil {
		t.Fatal(err)
	}
	opTok, _, _ := store.NewToken()
	_, opCSRF, _ := st.CreateAdminSession(opTok, opID, "127.0.0.1", now)

	cid, err := st.CreateCustomer(&store.Customer{
		Username: "alice", PasswordHash: "$2a$04$dummyhashdummyhashdummyhashdummyhashdummyhashdummyha",
		MaxDevices: 2, DownloadBps: 10_000_000, UploadBps: 5_000_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateGrantDuration(cid, 1024*1024*1024, 3600, 0, now); err != nil {
		t.Fatal(err)
	}
	slot, err := st.CreateDeviceSlot(cid, "Phone", "mobile", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.BindDeviceSlot(slot.ID, "aa:bb:cc:dd:ee:11", "primary", now); err != nil {
		t.Fatal(err)
	}

	plat := kernel.For("mock", "br-lan", "192.168.1.1/24", nil, nil, false, 8080)
	eng := engine.New(st, plat, cfg, nil)
	srv := NewServer(cfg, eng)
	handler := srv.Handler()

	// Operator cannot delete subscriber -> 403
	r := httptest.NewRequest(http.MethodDelete, "/admin/api/v1/customers/"+cid, nil)
	r.Host = "10.0.0.2"
	r.Header.Set("X-CSRF-Token", opCSRF)
	r.AddCookie(&http.Cookie{Name: "bago_admin", Value: opTok})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, r)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for operator, got %d: %s", rec.Code, rec.Body.String())
	}

	// Owner deletes subscriber (bodyless DELETE without Content-Type)
	r = httptest.NewRequest(http.MethodDelete, "/admin/api/v1/customers/"+cid, nil)
	r.Host = "10.0.0.2"
	r.Header.Set("X-CSRF-Token", ownerCSRF)
	r.AddCookie(&http.Cookie{Name: "bago_admin", Value: ownerTok})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, r)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for owner DELETE, got %d: %s", rec.Code, rec.Body.String())
	}

	if _, err := st.CustomerByID(cid); err != store.ErrNotFound {
		t.Fatalf("expected customer deleted, got err=%v", err)
	}
	if grants, _ := st.CustomerGrants(cid); len(grants) != 0 {
		t.Fatalf("expected grants deleted, got %d", len(grants))
	}
	if devs, _ := st.CustomerDevices(cid); len(devs) != 0 {
		t.Fatalf("expected devices deactivated, got %d", len(devs))
	}
}
