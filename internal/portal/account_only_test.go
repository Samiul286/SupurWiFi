package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"bago/internal/config"
	"bago/internal/engine"
	"bago/internal/kernel"
	"bago/internal/store"
	"bago/internal/vcode"
	"golang.org/x/crypto/bcrypt"
)

type spyPlatform struct {
	admits   int
	releases int
	shapes   int
	unshapes int
}

func (s *spyPlatform) Profile() string { return "mock/v1" }
func (s *spyPlatform) IsMock() bool    { return true }
func (s *spyPlatform) DeviceIdent(addr string) (string, string) {
	return kernel.For("mock", "br-lan", "192.168.1.1/24", nil, nil, false, 8080).DeviceIdent(addr)
}
func (s *spyPlatform) Setup(ctx context.Context) error  { return nil }
func (s *spyPlatform) Teardown(ctx context.Context) error { return nil }
func (s *spyPlatform) Admit(ctx context.Context, mac, ip string, ttl int) error {
	s.admits++
	return nil
}
func (s *spyPlatform) Release(ctx context.Context, mac, ip string) error {
	s.releases++
	return nil
}
func (s *spyPlatform) Shape(ctx context.Context, ip string, sh kernel.Shaper) error {
	s.shapes++
	return nil
}
func (s *spyPlatform) Unshape(ctx context.Context, ip string) error {
	s.unshapes++
	return nil
}
func (s *spyPlatform) Stats(ctx context.Context) (map[string]uint64, map[string]uint64) {
	return map[string]uint64{}, map[string]uint64{}
}
func (s *spyPlatform) Rebuild(ctx context.Context) error                        { return nil }
func (s *spyPlatform) ApplyFamilyFilter(ctx context.Context, on bool, p string) error { return nil }

func newTestServer(t *testing.T) (*Server, *spyPlatform) {
	t.Helper()
	dir := t.TempDir()
	ntp := filepath.Join(dir, "ntp-synced")
	if err := os.WriteFile(ntp, []byte{}, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.InitEntity("Test WiFi", "Asia/Dhaka", "BDT"); err != nil {
		t.Fatal(err)
	}
	cfg := &config.NodeConfig{
		Platform:  "mock",
		DataDir:   filepath.Join(dir, "data"),
		PortalDir: dir,
		NTPMarker: ntp,
		Network: config.Network{
			LanInterface:   "br-lan",
			LanSubnet:      "192.168.1.1/24",
			GateTTLSeconds: 20,
			PortalPort:     8080,
			MaxSessions:    50,
		},
	}
	plat := &spyPlatform{}
	eng := engine.New(st, plat, cfg, nil)
	return NewServer(cfg, eng), plat
}

func doJSON(t *testing.T, srv *Server, remoteAddr, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = remoteAddr
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	var out map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s status=%d bad json: %s", method, path, rr.Code, rr.Body.String())
	}
	return rr.Code, out
}

func seedCustomer(t *testing.T, st *store.Store, username, pass string, maxDevices int) string {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	name := "Customer " + username
	id, err := st.CreateCustomer(&store.Customer{
		Username:     username,
		DisplayName:  &name,
		PasswordHash: string(hash),
		MaxDevices:   maxDevices,
		DownloadBps:  4000000,
		UploadBps:    1000000,
		Active:       true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func seedVoucher(t *testing.T, st *store.Store, code string, limitBytes, consumed int64) string {
	t.Helper()
	key, err := st.Secret("voucher_hmac_key", 32)
	if err != nil {
		t.Fatal(err)
	}
	id := store.UUID()
	now := time.Now().Unix()
	digest := vcode.Digest(key, vcode.Normalize(code))
	_, err = st.Core.Exec(`insert into voucher(id, batch_id, package_id, code_digest, label, download_bps, upload_bps,
		limit_bytes, duration_seconds, price_minor, schedule_json, valid_until, status, local_consumed, others_consumed)
		values (?, 1000001, 1000001, ?, 'Card', 2000000, 1000000, ?, 3600, 100, 'null', ?, 'ready', ?, 0)`,
		id, digest, limitBytes, now+86400, consumed)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestQuotaEndedCustomerReadOnlyFlow(t *testing.T) {
	srv, plat := newTestServer(t)
	st := srv.Engine.Store
	now := srv.Engine.Now()
	addr := "127.0.0.1:40001"
	mac, _ := plat.DeviceIdent(addr)

	custID := seedCustomer(t, st, "ahmed", "Pass12345", 2)
	// Active-window grant that is fully exhausted.
	gid, err := st.CreateGrant(custID, 1000, 30, 5000, now.Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Core.Exec(`update quota_grant set local_consumed = 1000 where id = ?`, gid); err != nil {
		t.Fatal(err)
	}
	// Historical expired grant.
	oldGID := store.UUID()
	_, err = st.Core.Exec(`insert into quota_grant(id, customer_id, limit_bytes, starts_at, expires_at, active, deleted, rev, local_consumed, others_consumed, usage_dirty, price_minor)
		values (?, ?, 2000, ?, ?, 1, 0, 0, 1500, 0, 0, 0)`,
		oldGID, custID, now.Add(-60*24*time.Hour).Unix(), now.Add(-30*24*time.Hour).Unix())
	if err != nil {
		t.Fatal(err)
	}
	// Pre-bound primary device.
	slot, err := st.CreateDeviceSlot(custID, "Phone", "mobile", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.BindDeviceSlot(slot.ID, mac, "primary", now); err != nil {
		t.Fatal(err)
	}

	// 1. Preview returns account_only without opening a session or setting account view.
	code, resp := doJSON(t, srv, addr, http.MethodPost, "/api/preview", map[string]any{
		"kind": "customer", "username": "ahmed", "password": "Pass12345", "request_id": "r1",
	})
	if code != 200 || resp["decision"] != "stop" || resp["reason"] != "exhausted" || resp["next_step"] != "account_only" || resp["read_only"] != true {
		t.Fatalf("unexpected preview payload: status=%d resp=%v", code, resp)
	}
	if resp["session_id"] != "" {
		t.Fatalf("expected empty session_id, got %v", resp["session_id"])
	}
	if grants, ok := resp["quota_grants"].([]any); !ok || len(grants) != 2 {
		t.Fatalf("expected 2 grants (exhausted + expired), got %v", resp["quota_grants"])
	}
	if _, statusResp := doJSON(t, srv, addr, http.MethodGet, "/api/status", nil); statusResp["read_only"] == true {
		t.Fatalf("preview must stay dry-run and not set account view: %v", statusResp)
	}

	// 2. Login establishes read-only account view WITHOUT opening an internet session.
	code, resp = doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "customer", "username": "ahmed", "password": "Pass12345", "request_id": "r2",
	})
	if code != 200 || resp["decision"] != "stop" || resp["reason"] != "exhausted" || resp["next_step"] != "account_only" || resp["read_only"] != true {
		t.Fatalf("unexpected login payload: status=%d resp=%v", code, resp)
	}
	if plat.admits != 0 || plat.shapes != 0 || srv.Engine.ActiveSessionsCount() != 0 {
		t.Fatalf("expected no session or kernel admission: admits=%d shapes=%d sessions=%d", plat.admits, plat.shapes, srv.Engine.ActiveSessionsCount())
	}

	// 3. Status reports disconnected + read_only snapshot.
	code, status := doJSON(t, srv, addr, http.MethodGet, "/api/status", nil)
	if code != 200 || status["connected"] != false || status["read_only"] != true || status["reason"] != "exhausted" {
		t.Fatalf("unexpected status: %d %v", code, status)
	}
	sessMap, ok := status["session"].(map[string]any)
	if !ok || sessMap["kind"] != "customer" || sessMap["read_only"] != true || sessMap["consumed_bytes"] != "1000" {
		t.Fatalf("unexpected status session snapshot: %v", status["session"])
	}

	// 4. Devices GET works read-only; all mutating and live-session endpoints return 401.
	code, devResp := doJSON(t, srv, addr, http.MethodGet, "/api/devices", nil)
	if code != 200 || devResp["read_only"] != true || devResp["can_manage_devices"] != false {
		t.Fatalf("unexpected read-only devices response: %d %v", code, devResp)
	}
	devs, _ := devResp["devices"].([]any)
	if len(devs) != 1 {
		t.Fatalf("expected 1 registered device, got %v", devResp["devices"])
	}
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/api/devices", map[string]any{"name": "Tab", "device_type": "tablet"}},
		{http.MethodPatch, "/api/devices/" + slot.ID, map[string]any{"name": "Renamed", "device_type": "mobile"}},
		{http.MethodPost, "/api/devices/" + slot.ID + "/primary", map[string]any{}},
		{http.MethodPost, "/api/devices/" + slot.ID + "/unbind", map[string]any{}},
		{http.MethodGet, "/api/connections", nil},
		{http.MethodPost, "/api/disconnect", map[string]any{"scope": "all"}},
	} {
		code, errResp := doJSON(t, srv, addr, tc.method, tc.path, tc.body)
		if code != http.StatusUnauthorized {
			t.Fatalf("%s %s expected 401, got %d %v", tc.method, tc.path, code, errResp)
		}
	}

	// 5. Logout ends read-only account view.
	code, out := doJSON(t, srv, addr, http.MethodPost, "/api/logout", map[string]any{})
	if code != 200 || out["stopped"] != true {
		t.Fatalf("unexpected logout: %d %v", code, out)
	}
	_, status = doJSON(t, srv, addr, http.MethodGet, "/api/status", nil)
	if status["connected"] != false || status["read_only"] == true || status["reason"] != "logout" {
		t.Fatalf("expected logged out status, got %v", status)
	}
	code, _ = doJSON(t, srv, addr, http.MethodGet, "/api/devices", nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for /api/devices after logout, got %d", code)
	}
}

func TestActiveCustomerExhaustedTransitionsToReadOnlyAndLogoutBlocksResume(t *testing.T) {
	srv, plat := newTestServer(t)
	st := srv.Engine.Store
	now := srv.Engine.Now()
	addr := "127.0.0.1:40002"

	custID := seedCustomer(t, st, "sara", "Pass12345", 2)
	gid, err := st.CreateGrant(custID, 500, 30, 0, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	code, resp := doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "customer", "username": "sara", "password": "Pass12345", "request_id": "r1",
	})
	if code != 200 || resp["decision"] != "continue" {
		t.Fatalf("expected active customer login, got %d %v", code, resp)
	}
	if plat.admits != 1 {
		t.Fatalf("expected 1 admit, got %d", plat.admits)
	}

	// Exhaust grant mid-session and tick.
	if _, err := st.Core.Exec(`update quota_grant set local_consumed = 500 where id = ?`, gid); err != nil {
		t.Fatal(err)
	}
	srv.Engine.Tick()

	if srv.Engine.ActiveSessionsCount() != 0 {
		t.Fatalf("expected session closed on exhaustion")
	}
	code, status := doJSON(t, srv, addr, http.MethodGet, "/api/status", nil)
	if code != 200 || status["connected"] != false || status["read_only"] != true || status["reason"] != "exhausted" {
		t.Fatalf("expected read-only status after mid-session exhaustion, got %d %v", code, status)
	}
	code, devResp := doJSON(t, srv, addr, http.MethodGet, "/api/devices", nil)
	if code != 200 || devResp["read_only"] != true {
		t.Fatalf("expected read-only devices after exhaustion, got %d %v", code, devResp)
	}

	// Logout clears view and suppresses known-device auto-resume.
	doJSON(t, srv, addr, http.MethodPost, "/api/logout", map[string]any{})
	_, known := doJSON(t, srv, addr, http.MethodGet, "/api/known-device", nil)
	if known["known"] != false {
		t.Fatalf("expected known=false after logout, got %v", known)
	}
	_, resume := doJSON(t, srv, addr, http.MethodPost, "/api/resume", map[string]any{"request_id": "r2"})
	if resume["read_only"] == true || resume["next_step"] == "account_only" || resume["decision"] != "stop" {
		t.Fatalf("expected resume denied after logout, got %v", resume)
	}
}

func TestQuotaEndedUnboundCustomerAndGatesAndReplenish(t *testing.T) {
	srv, plat := newTestServer(t)
	st := srv.Engine.Store
	now := srv.Engine.Now()
	addr := "127.0.0.1:40003"

	// Customer with expired grant and NO bound devices.
	custID := seedCustomer(t, st, "mona", "Pass12345", 2)
	_, err := st.Core.Exec(`insert into quota_grant(id, customer_id, limit_bytes, starts_at, expires_at, active, deleted, rev, local_consumed, others_consumed, usage_dirty, price_minor)
		values (?, ?, 4000, ?, ?, 1, 0, 0, 1200, 0, 0, 0)`,
		store.UUID(), custID, now.Add(-10*24*time.Hour).Unix(), now.Add(-24*time.Hour).Unix())
	if err != nil {
		t.Fatal(err)
	}
	code, resp := doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "customer", "username": "mona", "password": "Pass12345", "request_id": "r1",
	})
	if code != 200 || resp["read_only"] != true || resp["next_step"] != "account_only" {
		t.Fatalf("expected unbound expired customer read-only login, got %d %v", code, resp)
	}
	if st.CountBoundDevices(custID) != 0 || plat.admits != 0 {
		t.Fatalf("expected no binding and no admission for read-only login")
	}

	// Replenishing quota clears read-only view without opening a session.
	if _, err := st.CreateGrant(custID, 10000, 30, 0, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	_, status := doJSON(t, srv, addr, http.MethodGet, "/api/status", nil)
	if status["connected"] != false || status["read_only"] == true {
		t.Fatalf("expected read-only view cleared after grant added, got %v", status)
	}
	if srv.Engine.ActiveSessionsCount() != 0 {
		t.Fatalf("expected no session opened automatically on replenish")
	}

	// Banned quota-ended customer stays denied with banned.
	bannedID := seedCustomer(t, st, "bannedu", "Pass12345", 2)
	if _, err := st.AddRestriction("", bannedID, "", "abuse", 0, now); err != nil {
		t.Fatal(err)
	}
	_, resp = doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "customer", "username": "bannedu", "password": "Pass12345", "request_id": "r2",
	})
	if resp["decision"] != "stop" || resp["reason"] != "banned" || resp["read_only"] == true {
		t.Fatalf("expected banned denial, got %v", resp)
	}

	// Paused customer enters read-only account view (stays offline, never denied as invalid).
	pausedID := seedCustomer(t, st, "pausedu", "Pass12345", 2)
	if _, err := st.Core.Exec(`update customer_account set active = 0 where id = ?`, pausedID); err != nil {
		t.Fatal(err)
	}
	_, resp = doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "customer", "username": "pausedu", "password": "Pass12345", "request_id": "r3",
	})
	if resp["decision"] != "stop" || resp["reason"] != "paused" || resp["next_step"] != "account_only" || resp["read_only"] != true {
		t.Fatalf("expected paused read-only account view, got %v", resp)
	}
	if srv.Engine.ActiveSessionsCount() != 0 {
		t.Fatalf("paused customer must stay offline")
	}
}

func TestPausedCustomerReadOnlyAndUnpauseAndMidSessionPause(t *testing.T) {
	srv, plat := newTestServer(t)
	st := srv.Engine.Store
	now := srv.Engine.Now()
	addr := "127.0.0.1:40008"

	custID := seedCustomer(t, st, "pausedbal", "Pass12345", 2)
	if _, err := st.CreateGrant(custID, 5000, 30, 0, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Core.Exec(`update customer_account set active = 0 where id = ?`, custID); err != nil {
		t.Fatal(err)
	}

	// Preview is dry-run and preserves remaining balance visibility.
	code, resp := doJSON(t, srv, addr, http.MethodPost, "/api/preview", map[string]any{
		"kind": "customer", "username": "pausedbal", "password": "Pass12345", "request_id": "p1",
	})
	if code != 200 || resp["decision"] != "stop" || resp["reason"] != "paused" || resp["next_step"] != "account_only" || resp["read_only"] != true {
		t.Fatalf("unexpected paused preview: %d %v", code, resp)
	}
	if resp["eligible_remaining_bytes"] != "5000" {
		t.Fatalf("expected paused customer remaining balance 5000, got %v", resp["eligible_remaining_bytes"])
	}
	if _, stResp := doJSON(t, srv, addr, http.MethodGet, "/api/status", nil); stResp["read_only"] == true {
		t.Fatalf("paused preview must not persist account view: %v", stResp)
	}

	// Login opens read-only view only — stays offline at kernel & session layer.
	code, resp = doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "customer", "username": "pausedbal", "password": "Pass12345", "request_id": "p2",
	})
	if code != 200 || resp["reason"] != "paused" || resp["read_only"] != true || plat.admits != 0 || srv.Engine.ActiveSessionsCount() != 0 {
		t.Fatalf("expected offline read-only login for paused customer: %d %v admits=%d", code, resp, plat.admits)
	}
	_, stResp := doJSON(t, srv, addr, http.MethodGet, "/api/status", nil)
	if stResp["connected"] != false || stResp["read_only"] != true || stResp["reason"] != "paused" {
		t.Fatalf("expected paused read-only status, got %v", stResp)
	}
	cp := doCapport(t, srv, addr, "/api/capport")
	if cp["captive"] != true {
		t.Fatalf("expected captive=true for paused customer, got %v", cp)
	}
	code, devResp := doJSON(t, srv, addr, http.MethodGet, "/api/devices", nil)
	if code != 200 || devResp["read_only"] != true || devResp["can_manage_devices"] != false {
		t.Fatalf("expected read-only devices for paused customer: %d %v", code, devResp)
	}
	code, _ = doJSON(t, srv, addr, http.MethodPost, "/api/devices", map[string]any{"name": "Tab", "device_type": "tablet"})
	if code != http.StatusUnauthorized {
		t.Fatalf("expected 401 mutating devices while paused, got %d", code)
	}

	// Un-pausing clears read-only view without silently opening a session.
	if _, err := st.Core.Exec(`update customer_account set active = 1 where id = ?`, custID); err != nil {
		t.Fatal(err)
	}
	_, stResp = doJSON(t, srv, addr, http.MethodGet, "/api/status", nil)
	if stResp["connected"] != false || stResp["read_only"] == true || srv.Engine.ActiveSessionsCount() != 0 {
		t.Fatalf("expected read-only cleared on unpause without auto-connect, got %v", stResp)
	}

	// Now login connects; pausing mid-session transitions back to paused read-only view.
	_, resp = doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "customer", "username": "pausedbal", "password": "Pass12345", "request_id": "p3",
	})
	if resp["decision"] != "continue" || plat.admits != 1 {
		t.Fatalf("expected connected after unpause, got %v admits=%d", resp, plat.admits)
	}
	if _, err := st.Core.Exec(`update customer_account set active = 0 where id = ?`, custID); err != nil {
		t.Fatal(err)
	}
	srv.Engine.Tick()
	if srv.Engine.ActiveSessionsCount() != 0 {
		t.Fatalf("expected active session closed when paused")
	}
	_, stResp = doJSON(t, srv, addr, http.MethodGet, "/api/status", nil)
	if stResp["connected"] != false || stResp["read_only"] != true || stResp["reason"] != "paused" {
		t.Fatalf("expected paused read-only view after mid-session pause, got %v", stResp)
	}
}

func TestRememberedAccountAndVoucherConnectAndPasswordHashRejected(t *testing.T) {
	srv, plat := newTestServer(t)
	st := srv.Engine.Store
	now := srv.Engine.Now()
	custAddr := "127.0.0.1:40009"
	vouchAddr := "127.0.0.1:40010"

	custID := seedCustomer(t, st, "remuser", "Pass12345", 2)
	if _, err := st.CreateGrant(custID, 5000, 30, 0, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	c, err := st.CustomerByID(custID)
	if err != nil {
		t.Fatal(err)
	}

	// Security: raw bcrypt hash must NOT authenticate via password field.
	_, resp := doJSON(t, srv, custAddr, http.MethodPost, "/api/login", map[string]any{
		"kind": "customer", "username": "remuser", "password": c.PasswordHash, "request_id": "sec1",
	})
	if resp["decision"] != "stop" || resp["reason"] != "invalid_credentials" {
		t.Fatalf("raw bcrypt hash must be rejected, got %v", resp)
	}

	// Initial customer login -> kick (not explicit logout) -> remembered preview + resume works!
	_, resp = doJSON(t, srv, custAddr, http.MethodPost, "/api/login", map[string]any{
		"kind": "customer", "username": "remuser", "password": "Pass12345", "request_id": "rc1",
	})
	if resp["decision"] != "continue" {
		t.Fatalf("expected initial customer login continue, got %v", resp)
	}
	macCust, _ := plat.DeviceIdent(custAddr)
	if err := srv.Engine.KickByMAC(macCust); err != nil {
		t.Fatal(err)
	}
	_, known := doJSON(t, srv, custAddr, http.MethodGet, "/api/known-device", nil)
	if known["known"] != true {
		t.Fatalf("expected customer device remembered after kick, got %v", known)
	}
	_, resp = doJSON(t, srv, custAddr, http.MethodPost, "/api/preview", map[string]any{
		"kind": "remembered", "request_id": "rc2",
	})
	if resp["decision"] != "ready" || resp["kind"] != "customer" {
		t.Fatalf("expected remembered customer preview ready, got %v", resp)
	}
	_, resp = doJSON(t, srv, custAddr, http.MethodPost, "/api/resume", map[string]any{
		"kind": "remembered", "request_id": "rc3",
	})
	if resp["decision"] != "continue" || resp["kind"] != "customer" {
		t.Fatalf("expected remembered customer resume continue, got %v", resp)
	}

	// Explicit logout from an active customer session blocks auto-resume.
	doJSON(t, srv, custAddr, http.MethodPost, "/api/logout", map[string]any{})
	_, known = doJSON(t, srv, custAddr, http.MethodGet, "/api/known-device", nil)
	if known["known"] != false {
		t.Fatalf("expected known=false after active customer logout, got %v", known)
	}
	_, resp = doJSON(t, srv, custAddr, http.MethodPost, "/api/resume", map[string]any{
		"kind": "remembered", "request_id": "rc4",
	})
	if resp["decision"] != "stop" {
		t.Fatalf("expected remembered resume denied after customer logout, got %v", resp)
	}

	// Remembered voucher preview + resume also works (previously broken with code="known").
	seedVoucher(t, st, "99887766", 5000, 0)
	_, resp = doJSON(t, srv, vouchAddr, http.MethodPost, "/api/login", map[string]any{
		"kind": "voucher", "voucher_code": "99887766", "request_id": "rv1",
	})
	if resp["decision"] != "continue" {
		t.Fatalf("expected voucher login continue, got %v", resp)
	}
	macVouch, _ := plat.DeviceIdent(vouchAddr)
	if err := srv.Engine.KickByMAC(macVouch); err != nil {
		t.Fatal(err)
	}
	_, resp = doJSON(t, srv, vouchAddr, http.MethodPost, "/api/preview", map[string]any{
		"kind": "remembered", "request_id": "rv2",
	})
	if resp["decision"] != "ready" || resp["kind"] != "voucher" {
		t.Fatalf("expected remembered voucher preview ready, got %v", resp)
	}
	_, resp = doJSON(t, srv, vouchAddr, http.MethodPost, "/api/resume", map[string]any{
		"kind": "remembered", "request_id": "rv3",
	})
	if resp["decision"] != "continue" || resp["kind"] != "voucher" {
		t.Fatalf("expected remembered voucher resume continue, got %v", resp)
	}
}

func TestExhaustedVoucherBehaviorUnchanged(t *testing.T) {
	srv, _ := newTestServer(t)
	st := srv.Engine.Store
	addr := "127.0.0.1:40004"

	seedVoucher(t, st, "11223344", 1000, 1000)
	for _, op := range []string{"/api/preview", "/api/login"} {
		code, resp := doJSON(t, srv, addr, http.MethodPost, op, map[string]any{
			"kind": "voucher", "voucher_code": "11223344", "request_id": "rv1",
		})
		if code != 200 || resp["decision"] != "stop" || resp["reason"] != "exhausted" || resp["next_step"] != "denied" {
			t.Fatalf("%s exhausted voucher changed: %d %v", op, code, resp)
		}
		if resp["read_only"] == true {
			t.Fatalf("%s exhausted voucher must not set read_only", op)
		}
	}

	// Active voucher exhausted mid-session closes without read-only view.
	vid := seedVoucher(t, st, "55667788", 1000, 0)
	_, resp := doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "voucher", "voucher_code": "55667788", "request_id": "rv2",
	})
	if resp["decision"] != "continue" {
		t.Fatalf("expected voucher login continue, got %v", resp)
	}
	if _, err := st.Core.Exec(`update voucher set local_consumed = 1000 where id = ?`, vid); err != nil {
		t.Fatal(err)
	}
	srv.Engine.Tick()

	_, status := doJSON(t, srv, addr, http.MethodGet, "/api/status", nil)
	if status["connected"] != false || status["reason"] != "exhausted" || status["read_only"] == true || status["session"] != nil {
		t.Fatalf("voucher exhaustion status changed: %v", status)
	}
	code, _ := doJSON(t, srv, addr, http.MethodGet, "/api/devices", nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for /api/devices after voucher exhaustion, got %d", code)
	}
}

func TestDualBoundVoucherDoesNotSeeCustomerReadOnlyNotice(t *testing.T) {
	srv, plat := newTestServer(t)
	st := srv.Engine.Store
	now := srv.Engine.Now()
	addr := "127.0.0.1:40005"
	mac, _ := plat.DeviceIdent(addr)

	// Dual-bind MAC to a quota-ended customer and also use a voucher on it.
	custID := seedCustomer(t, st, "dualcust", "Pass12345", 2)
	slot, err := st.CreateDeviceSlot(custID, "Shared", "mobile", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.BindDeviceSlot(slot.ID, mac, "primary", now); err != nil {
		t.Fatal(err)
	}

	// Customer signs into read-only view on this MAC.
	_, resp := doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "customer", "username": "dualcust", "password": "Pass12345", "request_id": "dc1",
	})
	if resp["read_only"] != true {
		t.Fatalf("expected customer read_only view, got %v", resp)
	}

	// Now a voucher holder signs in on the same MAC and later exhausts the card.
	vid := seedVoucher(t, st, "77889900", 1000, 0)
	_, resp = doJSON(t, srv, addr, http.MethodPost, "/api/preview", map[string]any{
		"kind": "voucher", "voucher_code": "77889900", "request_id": "dv1",
	})
	if resp["decision"] != "ready" || resp["kind"] != "voucher" || resp["read_only"] == true {
		t.Fatalf("expected clean voucher preview on dual-bound MAC, got %v", resp)
	}
	_, resp = doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "voucher", "voucher_code": "77889900", "request_id": "dv1",
	})
	if resp["decision"] != "continue" || resp["kind"] != "voucher" || resp["read_only"] == true {
		t.Fatalf("expected clean voucher login on dual-bound MAC, got %v", resp)
	}
	if _, err := st.Core.Exec(`update voucher set local_consumed = 1000 where id = ?`, vid); err != nil {
		t.Fatal(err)
	}
	srv.Engine.Tick()

	_, status := doJSON(t, srv, addr, http.MethodGet, "/api/status", nil)
	if status["connected"] != false || status["reason"] != "exhausted" || status["read_only"] == true || status["session"] != nil {
		t.Fatalf("dual-bound exhausted voucher leaked customer notice: %v", status)
	}
	code, _ := doJSON(t, srv, addr, http.MethodGet, "/api/devices", nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for /api/devices after dual-bound voucher exhaustion, got %d", code)
	}

	// Simulate stale customer logout flag on MAC, then voucher session kicked:
	// voucher's real stop_reason must be preserved (not overwritten with "logout").
	srv.Engine.Logout(mac)
	vid2 := seedVoucher(t, st, "77889911", 2000, 0)
	_, resp = doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "voucher", "voucher_code": "77889911", "request_id": "dv2",
	})
	if resp["decision"] != "continue" {
		t.Fatalf("expected second voucher login continue, got %v", resp)
	}
	if err := srv.Engine.KickByMAC(mac); err != nil {
		t.Fatalf("kick voucher failed: %v", err)
	}
	_ = vid2
	_, status = doJSON(t, srv, addr, http.MethodGet, "/api/status", nil)
	if status["connected"] != false || status["reason"] != "kicked" || status["read_only"] == true || status["session"] != nil {
		t.Fatalf("expected voucher stop_reason=kicked on dual-bound MAC, got %v", status)
	}

	// Even if a customer's read-only view was previously entered and a voucher
	// session row exists after it, ActiveAccountView must reject the stale view.
	_, resp = doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "customer", "username": "dualcust", "password": "Pass12345", "request_id": "dc2",
	})
	if resp["read_only"] != true {
		t.Fatalf("expected customer read_only view again, got %v", resp)
	}
	if _, ok := srv.Engine.ActiveAccountView(mac); !ok {
		t.Fatalf("expected active customer account view right after customer login")
	}
	// Backdate view check by inserting a voucher session starting in the future.
	future := now.Add(time.Minute)
	if err := st.InsertSession(&store.Session{
		ID: store.UUID(), PrincipalKind: "voucher", PrincipalID: vid2,
		DeviceMAC: mac, DeviceIP: "127.0.0.1", DownloadBps: 1, UploadBps: 1,
		RevisitAt: future.Add(time.Hour),
	}, future); err != nil {
		t.Fatal(err)
	}
	_ = st.CloseMACSessions(mac, "expired", "expired", future.Add(time.Second))
	if _, ok := srv.Engine.ActiveAccountView(mac); ok {
		t.Fatalf("expected stale customer account view invalidated by newer voucher session")
	}
}

func TestUnlimitedCustomerGrantFlow(t *testing.T) {
	srv, _ := newTestServer(t)
	st := srv.Engine.Store
	now := srv.Engine.Now()
	addr := "127.0.0.1:40006"

	custID := seedCustomer(t, st, "unlimcust", "Pass12345", 2)
	// Negative limit must be rejected.
	if _, err := st.CreateGrant(custID, -100, 30, 0, now); err == nil {
		t.Fatal("expected negative limit_bytes rejected")
	}

	// Without any grant -> enters read-only view.
	_, resp := doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "customer", "username": "unlimcust", "password": "Pass12345", "request_id": "u1",
	})
	if resp["read_only"] != true {
		t.Fatalf("expected read_only before unlimited grant, got %v", resp)
	}

	// Add an unlimited grant (limit_bytes = 0) -> clears read-only view.
	gid, err := st.CreateGrant(custID, 0, 30, 50000, now.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	_, status := doJSON(t, srv, addr, http.MethodGet, "/api/status", nil)
	if status["connected"] != false || status["read_only"] == true {
		t.Fatalf("expected read_only cleared after unlimited grant, got %v", status)
	}

	// Preview succeeds (unbound device hides quota details until bound).
	_, resp = doJSON(t, srv, addr, http.MethodPost, "/api/preview", map[string]any{
		"kind": "customer", "username": "unlimcust", "password": "Pass12345", "request_id": "u2",
	})
	if resp["decision"] != "ready" {
		t.Fatalf("expected ready preview, got %v", resp)
	}
	_, resp = doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "customer", "username": "unlimcust", "password": "Pass12345", "request_id": "u2",
	})
	if resp["decision"] != "continue" || resp["unlimited"] != true {
		t.Fatalf("expected continue unlimited login, got %v", resp)
	}

	// Usage accumulates on the unlimited grant without exhausting the session.
	if err := st.GrantAddUsage(custID, 123456789, now); err != nil {
		t.Fatal(err)
	}
	g, err := st.GrantByID(gid)
	if err != nil || g.LocalConsumed != 123456789 {
		t.Fatalf("expected unlimited grant usage tracked, got g=%v err=%v", g, err)
	}
	srv.Engine.Tick()
	if srv.Engine.ActiveSessionsCount() != 1 {
		t.Fatalf("expected unlimited session to stay active after heavy usage")
	}

	// Capport reports captive: false without bytes-remaining.
	cp := doCapport(t, srv, addr, "/api/capport")
	if cp["captive"] != false {
		t.Fatalf("expected captive=false for unlimited customer, got %v", cp)
	}
	if _, hasBytes := cp["bytes-remaining"]; hasBytes {
		t.Fatalf("expected bytes-remaining omitted for unlimited customer, got %v", cp)
	}
	if sec, ok := cp["seconds-remaining"].(float64); !ok || sec <= 0 {
		t.Fatalf("expected seconds-remaining > 0, got %v", cp["seconds-remaining"])
	}

	// Expire the unlimited grant -> transitions to read-only view and captive=true.
	if _, err := st.Core.Exec(`update quota_grant set expires_at = ? where id = ?`, now.Add(-time.Second).Unix(), gid); err != nil {
		t.Fatal(err)
	}
	srv.Engine.Tick()
	_, status = doJSON(t, srv, addr, http.MethodGet, "/api/status", nil)
	if status["connected"] != false || status["read_only"] != true || status["reason"] != "exhausted" {
		t.Fatalf("expected read_only after unlimited grant expired, got %v", status)
	}
	cp = doCapport(t, srv, addr, "/api/capport")
	if cp["captive"] != true {
		t.Fatalf("expected captive=true after unlimited grant expired, got %v", cp)
	}
}

func TestNoTimeLimitAndCustomDurationCustomerGrants(t *testing.T) {
	srv, _ := newTestServer(t)
	st := srv.Engine.Store
	now := srv.Engine.Now()
	addr := "127.0.0.1:40007"

	custID := seedCustomer(t, st, "notime", "Pass12345", 2)
	if _, err := st.CreateGrantDuration(custID, 1000, -1, 0, now); err == nil {
		t.Fatal("expected negative duration_seconds rejected")
	}

	// No time limit (durationSeconds = 0) + unlimited data (limitBytes = 0).
	gid, err := st.CreateGrantDuration(custID, 0, 0, 25000, now.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	g, err := st.GrantByID(gid)
	if err != nil || g.ExpiresAt != 0 {
		t.Fatalf("expected expires_at=0 for no-time-limit grant, got g=%v err=%v", g, err)
	}

	_, resp := doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "customer", "username": "notime", "password": "Pass12345", "request_id": "nt1",
	})
	if resp["decision"] != "continue" || resp["unlimited"] != true {
		t.Fatalf("expected unlimited no-time-limit login continue, got %v", resp)
	}
	if exp, ok := resp["expires_at"].(string); ok && exp != "" {
		t.Fatalf("expected empty expires_at for no-time-limit grant, got %q", exp)
	}
	cp := doCapport(t, srv, addr, "/api/capport")
	if cp["captive"] != false {
		t.Fatalf("expected captive=false, got %v", cp)
	}
	if _, hasSec := cp["seconds-remaining"]; hasSec {
		t.Fatalf("expected seconds-remaining omitted for no-time-limit grant, got %v", cp)
	}
	if _, hasBytes := cp["bytes-remaining"]; hasBytes {
		t.Fatalf("expected bytes-remaining omitted for unlimited grant, got %v", cp)
	}

	// Custom short duration (60s) on a second device/customer.
	cust2 := seedCustomer(t, st, "customdur", "Pass12345", 2)
	gid2, err := st.CreateGrantDuration(cust2, 5000, 60, 0, now)
	if err != nil {
		t.Fatal(err)
	}
	g2, err := st.GrantByID(gid2)
	if err != nil || g2.ExpiresAt != now.Unix()+60 {
		t.Fatalf("expected expires_at=%d, got %v err=%v", now.Unix()+60, g2, err)
	}
	doJSON(t, srv, addr, http.MethodPost, "/api/logout", map[string]any{})
	_, resp = doJSON(t, srv, addr, http.MethodPost, "/api/login", map[string]any{
		"kind": "customer", "username": "customdur", "password": "Pass12345", "request_id": "cd1",
	})
	if resp["decision"] != "continue" || resp["expires_at"] == "" {
		t.Fatalf("expected custom duration login continue with expires_at, got %v", resp)
	}
	cp = doCapport(t, srv, addr, "/api/capport")
	if sec, ok := cp["seconds-remaining"].(float64); !ok || sec <= 0 || sec > 60 {
		t.Fatalf("expected 0 < seconds-remaining <= 60, got %v", cp["seconds-remaining"])
	}
}
