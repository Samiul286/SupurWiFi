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

func TestParseUCIAndWirelessRadios(t *testing.T) {
	uci := `wireless.radio0=wifi-device
wireless.radio0.type='mac80211'
wireless.radio0.band='2g'
wireless.radio0.channel='1'
wireless.radio0.htmode='HE20'
wireless.default_radio0=wifi-iface
wireless.default_radio0.device='radio0'
wireless.default_radio0.network='lan'
wireless.default_radio0.mode='ap'
wireless.default_radio0.ssid='SuperWiFi'
wireless.default_radio0.encryption='none'
wireless.radio1=wifi-device
wireless.radio1.type='mac80211'
wireless.radio1.band='5g'
wireless.radio1.channel='36'
wireless.radio1.htmode='HE80'
wireless.default_radio1=wifi-iface
wireless.default_radio1.device='radio1'
wireless.default_radio1.ssid='SuperWiFi-5G'
wireless.default_radio1.encryption='psk2'
wireless.default_radio1.key='secret1234'
wireless.default_radio1.disabled='1'`
	status := `{"radio0":{"up":true},"radio1":{"up":true}}`
	radios := parseWirelessRadios(uci, []byte(status))
	if len(radios) != 2 {
		t.Fatalf("expected 2 radios, got %d", len(radios))
	}
	if !radios[0].Enabled || !radios[0].Up || radios[0].SSID != "SuperWiFi" || radios[0].Encryption != "none" {
		t.Fatalf("unexpected radio0: %+v", radios[0])
	}
	if radios[1].Enabled || radios[1].Up || !radios[1].HasKey || radios[1].Encryption != "psk2" {
		t.Fatalf("unexpected radio1: %+v", radios[1])
	}

	st := parseWANStatusJSON([]byte(`{"up":true,"l3_device":"pppoe-wan","proto":"pppoe","uptime":536,"ipv4-address":[{"address":"20.20.20.224","mask":32}]}`))
	if !st.Up || st.L3Device != "pppoe-wan" || st.IPv4 != "20.20.20.224/32" || st.Uptime != 536 {
		t.Fatalf("unexpected WAN status: %+v", st)
	}
}

func TestRouterNetEndpointsOwnerOnlyAndMockFlow(t *testing.T) {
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
	ownerID, _ := st.CreateAdmin("owner", "$2a$04$dummyhashdummyhashdummyhashdummyhashdummyhashdummyha", "owner", now)
	ownerTok, _, _ := store.NewToken()
	_, ownerCSRF, _ := st.CreateAdminSession(ownerTok, ownerID, "127.0.0.1", now)
	opID, _ := st.CreateAdmin("op", "$2a$04$dummyhashdummyhashdummyhashdummyhashdummyhashdummyha", "operator", now)
	opTok, _, _ := store.NewToken()
	_, opCSRF, _ := st.CreateAdminSession(opTok, opID, "127.0.0.1", now)

	plat := kernel.For("mock", "br-lan", "192.168.1.1/24", nil, nil, false, 8080)
	eng := engine.New(st, plat, cfg, nil)
	handler := NewServer(cfg, eng).Handler()

	call := func(tok, csrf, method, target, body string) *httptest.ResponseRecorder {
		var r *http.Request
		if body != "" {
			r = httptest.NewRequest(method, target, bytes.NewBufferString(body))
			r.Header.Set("Content-Type", "application/json")
		} else {
			r = httptest.NewRequest(method, target, nil)
		}
		r.Host = "10.0.0.2"
		if method != http.MethodGet {
			r.Header.Set("X-CSRF-Token", csrf)
		}
		r.AddCookie(&http.Cookie{Name: "bago_admin", Value: tok})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		return rec
	}

	// Operator rejected
	if rec := call(opTok, opCSRF, http.MethodGet, "/admin/api/v1/network/wan", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for operator WAN GET, got %d", rec.Code)
	}
	if rec := call(opTok, opCSRF, http.MethodGet, "/admin/api/v1/network/wireless", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for operator wireless GET, got %d", rec.Code)
	}

	// Owner WAN GET + PUT invalid static + PUT valid static
	if rec := call(ownerTok, ownerCSRF, http.MethodGet, "/admin/api/v1/network/wan", ""); rec.Code != http.StatusOK {
		t.Fatalf("WAN GET failed %d: %s", rec.Code, rec.Body.String())
	}
	if rec := call(ownerTok, ownerCSRF, http.MethodPut, "/admin/api/v1/network/wan", `{"proto":"static","ipaddr":"bad"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 invalid static, got %d", rec.Code)
	}
	if rec := call(ownerTok, ownerCSRF, http.MethodPut, "/admin/api/v1/network/wan", `{"proto":"pppoe","username":"newisp","password":"secret"}`); rec.Code != http.StatusOK {
		t.Fatalf("WAN PUT pppoe failed %d: %s", rec.Code, rec.Body.String())
	}

	// Owner wireless GET + PUT update
	rec := call(ownerTok, ownerCSRF, http.MethodGet, "/admin/api/v1/network/wireless", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("wireless GET failed %d: %s", rec.Code, rec.Body.String())
	}
	var wres struct {
		Radios []wifiRadioView `json:"radios"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &wres); err != nil || len(wres.Radios) != 2 {
		t.Fatalf("unexpected wireless GET: %s err=%v", rec.Body.String(), err)
	}
	if rec := call(ownerTok, ownerCSRF, http.MethodPut, "/admin/api/v1/network/wireless",
		`{"radio":"radio1","iface":"default_radio1","enabled":true,"ssid":"My5G","encryption":"psk2","key":"pass12345","country":"bd","channel":"36"}`); rec.Code != http.StatusOK {
		t.Fatalf("wireless PUT failed %d: %s", rec.Code, rec.Body.String())
	}
	if rec := call(ownerTok, ownerCSRF, http.MethodPut, "/admin/api/v1/network/wireless",
		`{"radio":"radio0","iface":"default_radio0","enabled":true,"ssid":"Bad","encryption":"psk2","key":"123","country":"BD","channel":"1"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 short WPA2 key, got %d", rec.Code)
	}
}
