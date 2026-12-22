package admin

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"

	"bago/internal/kernel"
)

var adminMACMu sync.Mutex

func normalizeMAC(raw string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "-", ":")
	if s == "" || s == "00:00:00:00:00:00" {
		return "", false
	}
	hw, err := net.ParseMAC(s)
	if err != nil || len(hw) != 6 {
		return "", false
	}
	return hw.String(), true
}

func (s *Server) callerDevice(r *http.Request) (mac, ip string) {
	rawMAC, rawIP := s.Engine.Plat.DeviceIdent(r.RemoteAddr)
	if m, ok := normalizeMAC(rawMAC); ok {
		return m, rawIP
	}
	return "", rawIP
}

func (s *Server) adminMACListCopy() []string {
	out := make([]string, 0, len(s.Cfg.Network.AdminMACs))
	for _, m := range s.Cfg.Network.AdminMACs {
		if nm, ok := normalizeMAC(m); ok {
			out = append(out, nm)
		}
	}
	return out
}

func (s *Server) adminMACsGet(w http.ResponseWriter, r *http.Request) {
	adminMACMu.Lock()
	macs := s.adminMACListCopy()
	adminMACMu.Unlock()
	curMAC, curIP := s.callerDevice(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"macs":        macs,
		"current_mac": curMAC,
		"current_ip":  curIP,
	})
}

func (s *Server) adminMACsAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MAC string `json:"mac"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_input")
		return
	}
	mac, ok := normalizeMAC(body.MAC)
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "invalid_mac")
		return
	}

	adminMACMu.Lock()
	defer adminMACMu.Unlock()

	if err := s.Cfg.AdminMACAdd(s.Engine.ConfigPath(), mac); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
		return
	}
	if syncer, ok := s.Engine.Plat.(kernel.AdminMACSyncer); ok {
		_ = syncer.SyncAdminMACs(r.Context(), []string{mac}, nil)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"macs":  s.adminMACListCopy(),
		"added": mac,
		"saved": true,
	})
}

func (s *Server) adminMACsDelete(w http.ResponseWriter, r *http.Request, raw string) {
	mac, ok := normalizeMAC(raw)
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "invalid_mac")
		return
	}
	curMAC, _ := s.callerDevice(r)

	adminMACMu.Lock()
	defer adminMACMu.Unlock()

	macs := s.adminMACListCopy()
	found := false
	for _, m := range macs {
		if m == mac {
			found = true
			break
		}
	}
	if !found {
		writeJSONError(w, http.StatusNotFound, "not_found")
		return
	}
	if len(macs) <= 1 {
		writeJSONError(w, http.StatusBadRequest, "cannot_remove_last_admin_mac")
		return
	}
	if curMAC != "" && mac == curMAC {
		writeJSONError(w, http.StatusBadRequest, "cannot_remove_current_device")
		return
	}
	if err := s.Cfg.AdminMACRM(s.Engine.ConfigPath(), mac); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
		return
	}
	if syncer, ok := s.Engine.Plat.(kernel.AdminMACSyncer); ok {
		_ = syncer.SyncAdminMACs(r.Context(), nil, []string{mac})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"macs":    s.adminMACListCopy(),
		"removed": mac,
		"saved":   true,
	})
}
