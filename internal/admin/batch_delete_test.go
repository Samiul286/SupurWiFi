package admin

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"bago/internal/config"
	"bago/internal/engine"
	"bago/internal/kernel"
	"bago/internal/store"
)

func TestDeleteBatchRemovesVouchersAndRejectsOperator(t *testing.T) {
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
	_, ownerCSRF, err := st.CreateAdminSession(ownerTok, ownerID, "127.0.0.1", now)
	if err != nil {
		t.Fatal(err)
	}
	opID, err := st.CreateAdmin("op", "$2a$04$dummyhashdummyhashdummyhashdummyhashdummyhashdummyha", "operator", now)
	if err != nil {
		t.Fatal(err)
	}
	opTok, _, _ := store.NewToken()
	_, opCSRF, err := st.CreateAdminSession(opTok, opID, "127.0.0.1", now)
	if err != nil {
		t.Fatal(err)
	}

	limit := int64(1024 * 1024 * 1024)
	dur := int64(3600)
	pkgJSON, err := st.CreatePackage(store.PackageJSON{
		Name: "1 GB Test", DownloadBps: 10_000_000, UploadBps: 5_000_000,
		LimitBytes: &limit, DurationSeconds: &dur, PriceMinor: 1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := st.PackageByID(pkgJSON.ID)
	if err != nil {
		t.Fatal(err)
	}
	batch, briefs, _, err := st.CreateBatch(pkg, "Test Batch", 3, 8, 30, 0, "", now)
	if err != nil {
		t.Fatal(err)
	}
	if len(briefs) != 3 {
		t.Fatalf("expected 3 vouchers, got %d", len(briefs))
	}

	plat := kernel.For("mock", "br-lan", "192.168.1.1/24", nil, nil, false, 8080)
	eng := engine.New(st, plat, cfg, nil)
	srv := NewServer(cfg, eng)
	handler := srv.Handler()

	// Operator cannot delete batch -> 403
	r := httptest.NewRequest(http.MethodDelete, "/admin/api/v1/batches/"+strconv.Itoa(batch.ID), nil)
	r.Host = "10.0.0.2"
	r.Header.Set("X-CSRF-Token", opCSRF)
	r.AddCookie(&http.Cookie{Name: "bago_admin", Value: opTok})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, r)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for operator, got %d: %s", rec.Code, rec.Body.String())
	}

	// Owner deletes batch cleanly (bodyless DELETE without Content-Type)
	r = httptest.NewRequest(http.MethodDelete, "/admin/api/v1/batches/"+strconv.Itoa(batch.ID), nil)
	r.Host = "10.0.0.2"
	r.Header.Set("X-CSRF-Token", ownerCSRF)
	r.AddCookie(&http.Cookie{Name: "bago_admin", Value: ownerTok})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, r)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for owner DELETE, got %d: %s", rec.Code, rec.Body.String())
	}

	if _, err := st.BatchByID(batch.ID); err != store.ErrNotFound {
		t.Fatalf("expected batch deleted, got err=%v", err)
	}
	for _, br := range briefs {
		if _, err := st.VoucherByID(br.ID); err != store.ErrNotFound {
			t.Fatalf("expected voucher %s deleted, got err=%v", br.ID, err)
		}
	}
}
