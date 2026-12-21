package portal

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBodylessCaptiveRedirects(t *testing.T) {
	srv, _ := newTestServer(t)

	for _, tc := range []struct {
		method string
		path   string
		loc    string
	}{
		{http.MethodGet, "/", "http://192.168.1.1/portal/"},
		{http.MethodGet, "/generate_204", "http://192.168.1.1/portal/?cp=1"},
		{http.MethodGet, "/hotspot-detect.html", "http://192.168.1.1/portal/?cp=1"},
		{http.MethodGet, "/connecttest.txt", "http://192.168.1.1/portal/?cp=1"},
		{http.MethodHead, "/generate_204", "http://192.168.1.1/portal/?cp=1"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.RemoteAddr = "127.0.0.1:41001"
		rr := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rr, req)

		if rr.Code != http.StatusFound {
			t.Fatalf("%s %s status=%d, want 302", tc.method, tc.path, rr.Code)
		}
		if got := rr.Header().Get("Location"); got != tc.loc {
			t.Fatalf("%s %s Location=%q, want %q", tc.method, tc.path, got, tc.loc)
		}
		if got := rr.Header().Get("Content-Length"); got != "0" {
			t.Fatalf("%s %s Content-Length=%q, want 0", tc.method, tc.path, got)
		}
		if rr.Body.Len() != 0 {
			t.Fatalf("%s %s expected empty body, got %q", tc.method, tc.path, rr.Body.String())
		}
	}
}

func doCapport(t *testing.T, srv *Server, addr, path string) map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.RemoteAddr = addr
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET %s status=%d body=%s", path, rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/captive+json") {
		t.Fatalf("GET %s Content-Type=%q, want application/captive+json", path, ct)
	}
	if cc := rr.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("GET %s Cache-Control=%q, want no-store", path, cc)
	}
	var out map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatalf("GET %s bad json: %s", path, rr.Body.String())
	}
	return out
}

func TestCapportStateTransitions(t *testing.T) {
	srv, _ := newTestServer(t)
	st := srv.Engine.Store
	now := srv.Engine.Now()
	addr := "127.0.0.1:41002"
	endpoints := []string{"/cgi-bin/capport-api.sh", "/api/capport"}

	// Non-GET/HEAD rejected with 405.
	for _, ep := range endpoints {
		req := httptest.NewRequest(http.MethodPost, ep, nil)
		req.RemoteAddr = addr
		rr := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rr, req)
		if rr.Code != http.StatusMethodNotAllowed {
			t.Fatalf("POST %s status=%d, want 405", ep, rr.Code)
		}
		req = httptest.NewRequest(http.MethodHead, ep, nil)
		req.RemoteAddr = addr
		rr = httptest.NewRecorder()
		srv.Handler().ServeHTTP(rr, req)
		if rr.Code != http.StatusOK || rr.Body.Len() != 0 {
			t.Fatalf("HEAD %s status=%d bodyLen=%d", ep, rr.Code, rr.Body.Len())
		}
		if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/captive+json") {
			t.Fatalf("HEAD %s Content-Type=%q", ep, ct)
		}
	}

	// 1. Unauthenticated -> captive: true with user-portal-url.
	for _, ep := range endpoints {
		cp := doCapport(t, srv, addr, ep)
		if cp["captive"] != true || cp["user-portal-url"] != "http://192.168.1.1/portal/" {
			t.Fatalf("unauth %s got %v", ep, cp)
		}
		if _, ok := cp["bytes-remaining"]; ok {
			t.Fatalf("unauth %s must omit bytes-remaining: %v", ep, cp)
		}
		if _, ok := cp["seconds-remaining"]; ok {
			t.Fatalf("unauth %s must omit seconds-remaining: %v", ep, cp)
		}
	}

	// 2. Active limited voucher -> captive: false with bytes & seconds remaining.
	seedVoucher(t, st, "22334455", 5000, 1000)
	doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "voucher", "voucher_code": "22334455", "request_id": "cv1",
	})
	for _, ep := range endpoints {
		cp := doCapport(t, srv, addr, ep)
		if cp["captive"] != false || cp["venue-info-url"] != "http://192.168.1.1/portal/" {
			t.Fatalf("voucher active %s got %v", ep, cp)
		}
		if _, ok := cp["user-portal-url"]; ok {
			t.Fatalf("voucher active %s must omit user-portal-url: %v", ep, cp)
		}
		if cp["bytes-remaining"] != float64(4000) {
			t.Fatalf("voucher active %s bytes-remaining=%v, want 4000", ep, cp["bytes-remaining"])
		}
		if sec, ok := cp["seconds-remaining"].(float64); !ok || sec <= 0 {
			t.Fatalf("voucher active %s seconds-remaining=%v, want > 0", ep, cp["seconds-remaining"])
		}
	}

	// 3. Logout -> captive: true.
	doJSON(t, srv, addr, http.MethodPost, "/api/logout", map[string]any{})
	for _, ep := range endpoints {
		cp := doCapport(t, srv, addr, ep)
		if cp["captive"] != true || cp["user-portal-url"] != "http://192.168.1.1/portal/" {
			t.Fatalf("after logout %s got %v", ep, cp)
		}
	}

	// 4. Unlimited voucher -> captive: false without bytes-remaining.
	seedVoucher(t, st, "99887766", 0, 0)
	doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "voucher", "voucher_code": "99887766", "request_id": "cv2",
	})
	cp := doCapport(t, srv, addr, "/api/capport")
	if cp["captive"] != false {
		t.Fatalf("unlimited voucher got %v", cp)
	}
	if _, ok := cp["bytes-remaining"]; ok {
		t.Fatalf("unlimited voucher must omit bytes-remaining: %v", cp)
	}
	doJSON(t, srv, addr, http.MethodPost, "/api/logout", map[string]any{})

	// 5. Quota-ended customer read-only view -> captive: true.
	custID := seedCustomer(t, st, "capcust", "Pass12345", 2)
	doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "customer", "username": "capcust", "password": "Pass12345", "request_id": "cc1",
	})
	for _, ep := range endpoints {
		cp = doCapport(t, srv, addr, ep)
		if cp["captive"] != true || cp["user-portal-url"] != "http://192.168.1.1/portal/" {
			t.Fatalf("quota-ended customer %s got %v", ep, cp)
		}
	}

	// 6. Active customer -> captive: false with bytes & seconds remaining.
	gid, err := st.CreateGrant(custID, 8000, 10, 0, now.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "customer", "username": "capcust", "password": "Pass12345", "request_id": "cc2",
	})
	cp = doCapport(t, srv, addr, "/cgi-bin/capport-api.sh")
	if cp["captive"] != false || cp["bytes-remaining"] != float64(8000) {
		t.Fatalf("active customer got %v", cp)
	}
	if sec, ok := cp["seconds-remaining"].(float64); !ok || sec <= 0 {
		t.Fatalf("active customer seconds-remaining=%v", cp["seconds-remaining"])
	}

	// 7. Customer exhausted mid-session -> captive: true (even in read-only view).
	if _, err := st.Core.Exec(`update quota_grant set local_consumed = 8000 where id = ?`, gid); err != nil {
		t.Fatal(err)
	}
	srv.Engine.Tick()
	for _, ep := range endpoints {
		cp = doCapport(t, srv, addr, ep)
		if cp["captive"] != true || cp["user-portal-url"] != "http://192.168.1.1/portal/" {
			t.Fatalf("exhausted customer %s got %v", ep, cp)
		}
	}
}
