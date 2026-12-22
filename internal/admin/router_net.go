package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type wanConfigView struct {
	Proto       string `json:"proto"` // dhcp | pppoe | static
	Device      string `json:"device"`
	Username    string `json:"username"`
	HasPassword bool   `json:"has_password"`
	IPAddr      string `json:"ipaddr"`
	Netmask     string `json:"netmask"`
	Gateway     string `json:"gateway"`
	DNS         string `json:"dns"`
}

type wanStatusView struct {
	Up       bool   `json:"up"`
	L3Device string `json:"l3_device"`
	Proto    string `json:"proto"`
	IPv4     string `json:"ipv4"`
	Uptime   int64  `json:"uptime"`
}

type wifiRadioView struct {
	Radio      string `json:"radio"`
	Iface      string `json:"iface"`
	Band       string `json:"band"`
	HTMode     string `json:"htmode"`
	Channel    string `json:"channel"`
	Country    string `json:"country"`
	Enabled    bool   `json:"enabled"`
	Up         bool   `json:"up"`
	SSID       string `json:"ssid"`
	Encryption string `json:"encryption"` // none | psk2
	HasKey     bool   `json:"has_key"`
}

var (
	routerNetMu sync.Mutex
	mockWAN     = wanConfigView{Proto: "pppoe", Device: "eth1", Username: "demo-user", HasPassword: true}
	mockRadios  = []wifiRadioView{
		{Radio: "radio0", Iface: "default_radio0", Band: "2g", HTMode: "HE20", Channel: "1", Country: "BD", Enabled: true, Up: true, SSID: "SuperWiFi", Encryption: "none"},
		{Radio: "radio1", Iface: "default_radio1", Band: "5g", HTMode: "HE80", Channel: "36", Country: "BD", Enabled: false, Up: false, SSID: "SuperWiFi-5G", Encryption: "none"},
	}
	countryRe = regexp.MustCompile(`^[A-Z]{2}$`)
	sectionRe = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)
	channelRe = regexp.MustCompile(`^(auto|[0-9]{1,3})$`)
)

func parseUCIKeyValues(raw string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		k := strings.TrimSpace(line[:eq])
		v := strings.TrimSpace(line[eq+1:])
		if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
			v = v[1 : len(v)-1]
			v = strings.ReplaceAll(v, `'\''`, `'`)
		}
		out[k] = v
	}
	return out
}

func parseWANStatusJSON(raw []byte) wanStatusView {
	var parsed struct {
		Up       bool   `json:"up"`
		L3Device string `json:"l3_device"`
		Proto    string `json:"proto"`
		Uptime   int64  `json:"uptime"`
		IPv4Addr []struct {
			Address string `json:"address"`
			Mask    int    `json:"mask"`
		} `json:"ipv4-address"`
	}
	_ = json.Unmarshal(raw, &parsed)
	st := wanStatusView{
		Up:       parsed.Up,
		L3Device: parsed.L3Device,
		Proto:    parsed.Proto,
		Uptime:   parsed.Uptime,
	}
	if len(parsed.IPv4Addr) > 0 && parsed.IPv4Addr[0].Address != "" {
		if parsed.IPv4Addr[0].Mask > 0 {
			st.IPv4 = fmt.Sprintf("%s/%d", parsed.IPv4Addr[0].Address, parsed.IPv4Addr[0].Mask)
		} else {
			st.IPv4 = parsed.IPv4Addr[0].Address
		}
	}
	return st
}

func parseWirelessRadios(uciRaw string, statusRaw []byte) []wifiRadioView {
	kv := parseUCIKeyValues(uciRaw)
	var statusMap map[string]struct {
		Up       bool `json:"up"`
		Disabled bool `json:"disabled"`
	}
	if len(statusRaw) > 0 {
		_ = json.Unmarshal(statusRaw, &statusMap)
	}

	var radios []string
	ifacesByRadio := map[string]string{}
	for k, v := range kv {
		if v == "wifi-device" && strings.HasPrefix(k, "wireless.") && strings.Count(k, ".") == 1 {
			radios = append(radios, strings.TrimPrefix(k, "wireless."))
		}
	}
	sort.Strings(radios)

	var ifaceNames []string
	for k, v := range kv {
		if v == "wifi-iface" && strings.HasPrefix(k, "wireless.") && strings.Count(k, ".") == 1 {
			ifaceNames = append(ifaceNames, strings.TrimPrefix(k, "wireless."))
		}
	}
	sort.Strings(ifaceNames)
	for _, ifn := range ifaceNames {
		dev := kv["wireless."+ifn+".device"]
		if dev == "" {
			continue
		}
		if _, exists := ifacesByRadio[dev]; !exists {
			ifacesByRadio[dev] = ifn
		}
	}

	out := make([]wifiRadioView, 0, len(radios))
	for _, r := range radios {
		ifn := ifacesByRadio[r]
		prefR := "wireless." + r + "."
		prefI := ""
		if ifn != "" {
			prefI = "wireless." + ifn + "."
		}
		enc := kv[prefI+"encryption"]
		if enc == "" || enc == "none" {
			enc = "none"
		} else if strings.HasPrefix(enc, "psk") || strings.HasPrefix(enc, "sae") {
			enc = "psk2"
		}
		rDisabled := kv[prefR+"disabled"] == "1"
		iDisabled := prefI != "" && kv[prefI+"disabled"] == "1"
		ch := kv[prefR+"channel"]
		if ch == "" {
			ch = "auto"
		}
		st := statusMap[r]
		out = append(out, wifiRadioView{
			Radio:      r,
			Iface:      ifn,
			Band:       kv[prefR+"band"],
			HTMode:     kv[prefR+"htmode"],
			Channel:    ch,
			Country:    kv[prefR+"country"],
			Enabled:    !rDisabled && !iDisabled && ifn != "",
			Up:         st.Up && !rDisabled && !iDisabled && ifn != "",
			SSID:       kv[prefI+"ssid"],
			Encryption: enc,
			HasKey:     prefI != "" && kv[prefI+"key"] != "",
		})
	}
	return out
}

func validIPv4(s string) bool {
	ip := net.ParseIP(strings.TrimSpace(s))
	return ip != nil && ip.To4() != nil
}

func runCmd(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	return cmd.CombinedOutput()
}

func uciSet(ctx context.Context, key, val string) error {
	out, err := runCmd(ctx, "uci", "set", key+"="+val)
	if err != nil {
		return fmt.Errorf("uci set %s: %s: %w", key, strings.TrimSpace(string(out)), err)
	}
	return nil
}

func uciDel(ctx context.Context, key string) {
	_, _ = runCmd(ctx, "uci", "-q", "delete", key)
}

func (s *Server) wanGet(w http.ResponseWriter, r *http.Request) {
	if s.Engine.Plat.IsMock() {
		routerNetMu.Lock()
		cfg := mockWAN
		routerNetMu.Unlock()
		st := wanStatusView{Up: true, L3Device: "pppoe-wan", Proto: cfg.Proto, IPv4: "20.20.20.224/32", Uptime: 536}
		if cfg.Proto == "static" && cfg.IPAddr != "" {
			st.IPv4 = cfg.IPAddr
			st.L3Device = cfg.Device
		} else if cfg.Proto == "dhcp" {
			st.L3Device = cfg.Device
		}
		writeJSON(w, http.StatusOK, map[string]any{"config": cfg, "status": st, "mock": true})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	uciOut, err := runCmd(ctx, "uci", "show", "network.wan")
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
		return
	}
	kv := parseUCIKeyValues(string(uciOut))
	proto := kv["network.wan.proto"]
	if proto == "" {
		proto = "dhcp"
	}
	cfg := wanConfigView{
		Proto:       proto,
		Device:      kv["network.wan.device"],
		Username:    kv["network.wan.username"],
		HasPassword: kv["network.wan.password"] != "",
		IPAddr:      kv["network.wan.ipaddr"],
		Netmask:     kv["network.wan.netmask"],
		Gateway:     kv["network.wan.gateway"],
		DNS:         kv["network.wan.dns"],
	}
	stRaw, _ := runCmd(ctx, "ubus", "call", "network.interface.wan", "status")
	st := parseWANStatusJSON(stRaw)
	writeJSON(w, http.StatusOK, map[string]any{"config": cfg, "status": st})
}

func (s *Server) wanPut(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Proto    string `json:"proto"`
		Username string `json:"username"`
		Password string `json:"password"`
		IPAddr   string `json:"ipaddr"`
		Netmask  string `json:"netmask"`
		Gateway  string `json:"gateway"`
		DNS      string `json:"dns"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_input")
		return
	}
	proto := strings.ToLower(strings.TrimSpace(body.Proto))
	username := strings.TrimSpace(body.Username)
	ipaddr := strings.TrimSpace(body.IPAddr)
	netmask := strings.TrimSpace(body.Netmask)
	gateway := strings.TrimSpace(body.Gateway)
	dns := strings.TrimSpace(strings.ReplaceAll(body.DNS, ",", " "))

	switch proto {
	case "dhcp":
	case "pppoe":
		if username == "" {
			writeJSONError(w, http.StatusBadRequest, "invalid_input")
			return
		}
	case "static":
		if !validIPv4(ipaddr) || !validIPv4(netmask) || !validIPv4(gateway) {
			writeJSONError(w, http.StatusBadRequest, "invalid_input")
			return
		}
		if dns != "" {
			for _, d := range strings.Fields(dns) {
				if !validIPv4(d) {
					writeJSONError(w, http.StatusBadRequest, "invalid_input")
					return
				}
			}
		}
	default:
		writeJSONError(w, http.StatusBadRequest, "invalid_input")
		return
	}

	if s.Engine.Plat.IsMock() {
		routerNetMu.Lock()
		mockWAN.Proto = proto
		mockWAN.Username = username
		if body.Password != "" {
			mockWAN.HasPassword = true
		}
		mockWAN.IPAddr = ipaddr
		mockWAN.Netmask = netmask
		mockWAN.Gateway = gateway
		mockWAN.DNS = dns
		routerNetMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"saved": true, "applied": true, "mock": true})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Ensure a valid PPPoE password exists when switching to PPPoE without supplying a new one.
	if proto == "pppoe" && body.Password == "" {
		existing, _ := runCmd(ctx, "uci", "-q", "get", "network.wan.password")
		if strings.TrimSpace(string(existing)) == "" {
			writeJSONError(w, http.StatusBadRequest, "invalid_input")
			return
		}
	}

	if err := uciSet(ctx, "network.wan.proto", proto); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
		return
	}
	switch proto {
	case "dhcp":
		uciDel(ctx, "network.wan.username")
		uciDel(ctx, "network.wan.password")
		uciDel(ctx, "network.wan.ipaddr")
		uciDel(ctx, "network.wan.netmask")
		uciDel(ctx, "network.wan.gateway")
		uciDel(ctx, "network.wan.dns")
	case "pppoe":
		if err := uciSet(ctx, "network.wan.username", username); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
			return
		}
		if body.Password != "" {
			if err := uciSet(ctx, "network.wan.password", body.Password); err != nil {
				writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
				return
			}
		}
		uciDel(ctx, "network.wan.ipaddr")
		uciDel(ctx, "network.wan.netmask")
		uciDel(ctx, "network.wan.gateway")
		uciDel(ctx, "network.wan.dns")
	case "static":
		uciDel(ctx, "network.wan.username")
		uciDel(ctx, "network.wan.password")
		if err := uciSet(ctx, "network.wan.ipaddr", ipaddr); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
			return
		}
		if err := uciSet(ctx, "network.wan.netmask", netmask); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
			return
		}
		if err := uciSet(ctx, "network.wan.gateway", gateway); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
			return
		}
		if dns != "" {
			_ = uciSet(ctx, "network.wan.dns", dns)
		} else {
			uciDel(ctx, "network.wan.dns")
		}
	}
	if _, err := runCmd(ctx, "uci", "commit", "network"); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
		return
	}
	// Reload asynchronously so the HTTP response returns cleanly.
	go func() {
		rctx, rcancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer rcancel()
		_, _ = runCmd(rctx, "/etc/init.d/network", "reload")
	}()
	writeJSON(w, http.StatusOK, map[string]any{"saved": true, "applied": true})
}

func (s *Server) wirelessGet(w http.ResponseWriter, r *http.Request) {
	if s.Engine.Plat.IsMock() {
		routerNetMu.Lock()
		out := make([]wifiRadioView, len(mockRadios))
		copy(out, mockRadios)
		routerNetMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"radios": out, "mock": true})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	uciOut, err := runCmd(ctx, "uci", "show", "wireless")
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
		return
	}
	statusOut, _ := runCmd(ctx, "wifi", "status")
	radios := parseWirelessRadios(string(uciOut), statusOut)
	writeJSON(w, http.StatusOK, map[string]any{"radios": radios})
}

func (s *Server) wirelessPut(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Radio      string `json:"radio"`
		Iface      string `json:"iface"`
		Enabled    bool   `json:"enabled"`
		SSID       string `json:"ssid"`
		Encryption string `json:"encryption"`
		Key        string `json:"key"`
		Country    string `json:"country"`
		Channel    string `json:"channel"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_input")
		return
	}
	radio := strings.TrimSpace(body.Radio)
	iface := strings.TrimSpace(body.Iface)
	ssid := strings.TrimSpace(body.SSID)
	enc := strings.ToLower(strings.TrimSpace(body.Encryption))
	country := strings.ToUpper(strings.TrimSpace(body.Country))
	channel := strings.ToLower(strings.TrimSpace(body.Channel))
	if !sectionRe.MatchString(radio) || !sectionRe.MatchString(iface) {
		writeJSONError(w, http.StatusBadRequest, "invalid_input")
		return
	}
	if len(ssid) < 1 || len(ssid) > 32 {
		writeJSONError(w, http.StatusBadRequest, "invalid_input")
		return
	}
	if enc != "none" && enc != "psk2" {
		writeJSONError(w, http.StatusBadRequest, "invalid_input")
		return
	}
	if enc == "psk2" && body.Key != "" && (len(body.Key) < 8 || len(body.Key) > 63) {
		writeJSONError(w, http.StatusBadRequest, "invalid_password")
		return
	}
	if country != "" && !countryRe.MatchString(country) {
		writeJSONError(w, http.StatusBadRequest, "invalid_input")
		return
	}
	if channel == "" {
		channel = "auto"
	}
	if !channelRe.MatchString(channel) {
		writeJSONError(w, http.StatusBadRequest, "invalid_input")
		return
	}

	if s.Engine.Plat.IsMock() {
		routerNetMu.Lock()
		for i := range mockRadios {
			if mockRadios[i].Radio == radio {
				if enc == "psk2" && body.Key == "" && !mockRadios[i].HasKey {
					routerNetMu.Unlock()
					writeJSONError(w, http.StatusBadRequest, "invalid_password")
					return
				}
				mockRadios[i].Enabled = body.Enabled
				mockRadios[i].Up = body.Enabled
				mockRadios[i].SSID = ssid
				mockRadios[i].Encryption = enc
				if enc == "none" {
					mockRadios[i].HasKey = false
				} else if body.Key != "" {
					mockRadios[i].HasKey = true
				}
				mockRadios[i].Country = country
				mockRadios[i].Channel = channel
			}
		}
		routerNetMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"saved": true, "applied": true, "mock": true})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if enc == "psk2" && body.Key == "" {
		existing, _ := runCmd(ctx, "uci", "-q", "get", "wireless."+iface+".key")
		if strings.TrimSpace(string(existing)) == "" {
			writeJSONError(w, http.StatusBadRequest, "invalid_password")
			return
		}
	}

	dis := "1"
	if body.Enabled {
		dis = "0"
		_ = uciSet(ctx, "wireless."+radio+".disabled", "0")
	}
	if err := uciSet(ctx, "wireless."+iface+".disabled", dis); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
		return
	}
	if err := uciSet(ctx, "wireless."+iface+".ssid", ssid); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
		return
	}
	if err := uciSet(ctx, "wireless."+iface+".encryption", enc); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
		return
	}
	if enc == "none" {
		uciDel(ctx, "wireless."+iface+".key")
	} else if body.Key != "" {
		if err := uciSet(ctx, "wireless."+iface+".key", body.Key); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
			return
		}
	}
	if country != "" {
		_ = uciSet(ctx, "wireless."+radio+".country", country)
	}
	_ = uciSet(ctx, "wireless."+radio+".channel", channel)

	if _, err := runCmd(ctx, "uci", "commit", "wireless"); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
		return
	}
	go func() {
		rctx, rcancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer rcancel()
		_, _ = runCmd(rctx, "wifi", "reload")
	}()
	writeJSON(w, http.StatusOK, map[string]any{"saved": true, "applied": true})
}
