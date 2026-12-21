package portal

import (
        "encoding/json"
        "errors"
        "net/http"
        "strconv"
        "strings"
        "time"
        "unicode/utf16"

        "bago/internal/engine"
        "bago/internal/store"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
        w.Header().Set("Content-Type", "application/json")
        w.WriteHeader(status)
        _ = json.NewEncoder(w).Encode(v)
}

func apiError(w http.ResponseWriter, status int, code string) {
        writeJSON(w, status, map[string]any{"error": map[string]string{"code": code}})
}

type authBody struct {
        Kind          string `json:"kind"`
        Code          string `json:"voucher_code"`
        Username      string `json:"username"`
        Password      string `json:"password"`
        BindingCode   string `json:"binding_code"`
        RequestID     string `json:"request_id"`
        SwitchID      string `json:"switch_id"`
        ConfirmSwitch bool   `json:"confirm_switch"`
}

// apiDispatch routes /api/* (unknown → JSON 404).
func (s *Server) apiDispatch(w http.ResponseWriter, r *http.Request) {
        path := strings.TrimPrefix(r.URL.Path, "/api")
        switch path {
        case "/capport":
                s.capport(w, r)
        case "/portal-config":
                if r.Method != http.MethodGet {
                        http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
                        return
                }
                s.portalConfig(w)
        case "/known-device":
                if r.Method != http.MethodGet {
                        http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
                        return
                }
                mac, _, _ := s.resolveDevice(r)
                writeJSON(w, http.StatusOK, s.Engine.KnownDevice(mac))
        case "/status":
                if r.Method != http.MethodGet {
                        http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
                        return
                }
                mac, ip, _ := s.resolveDevice(r)
                writeJSON(w, http.StatusOK, s.Engine.Status(mac, ip))
        case "/preview", "/login", "/resume":
                if r.Method != http.MethodPost {
                        apiError(w, http.StatusNotFound, "not_found")
                        return
                }
                s.authEndpoint(w, r, strings.TrimPrefix(path, "/"))
        case "/logout":
                if r.Method != http.MethodPost {
                        apiError(w, http.StatusNotFound, "not_found")
                        return
                }
                mac, _, _ := s.resolveDevice(r)
                writeJSON(w, http.StatusOK, map[string]bool{"stopped": s.Engine.Logout(mac)})
        case "/connections":
                if r.Method != http.MethodGet {
                        http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
                        return
                }
                mac, _, _ := s.resolveDevice(r)
                sess, err := s.Engine.Store.ActiveSessionByMAC(mac)
                if err != nil {
                        apiError(w, http.StatusUnauthorized, "active_session_required")
                        return
                }
                writeJSON(w, http.StatusOK, s.Engine.Connections(sess))
        case "/disconnect":
                if r.Method != http.MethodPost {
                        apiError(w, http.StatusNotFound, "not_found")
                        return
                }
                s.disconnect(w, r)
        case "/devices":
                s.devicesDispatch(w, r, "")
        default:
                if strings.HasPrefix(path, "/devices/") {
                        rest := strings.TrimPrefix(path, "/devices/")
                        switch {
                        case strings.HasSuffix(rest, "/primary"):
                                s.devicesDispatch(w, r, strings.TrimSuffix(rest, "/primary")+"#primary")
                        case strings.HasSuffix(rest, "/unbind"):
                                s.devicesDispatch(w, r, strings.TrimSuffix(rest, "/unbind")+"#unbind")
                        default:
                                s.devicesDispatch(w, r, rest)
                        }
                        return
                }
                apiError(w, http.StatusNotFound, "not_found")
        }
}

// capportView is the RFC 8908 Captive Portal API payload.
type capportView struct {
        Captive          bool   `json:"captive"`
        UserPortalURL    string `json:"user-portal-url,omitempty"`
        VenueInfoURL     string `json:"venue-info-url,omitempty"`
        SecondsRemaining *int64 `json:"seconds-remaining,omitempty"`
        BytesRemaining   *int64 `json:"bytes-remaining,omitempty"`
}

// capport serves RFC 8908 state at /cgi-bin/capport-api.sh and /api/capport.
func (s *Server) capport(w http.ResponseWriter, r *http.Request) {
        if r.Method != http.MethodGet && r.Method != http.MethodHead {
                http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
                return
        }
        mac, ip, _ := s.resolveDevice(r)
        portalURL := "http://" + s.lanIP() + "/portal/"
        st := s.Engine.Status(mac, ip)
        view := capportView{Captive: true, UserPortalURL: portalURL}
        if st.Connected && st.Session != nil {
                view = capportView{Captive: false, VenueInfoURL: portalURL}
                now := s.Engine.Now()
                if st.Session.ServerTime != "" {
                        if t, err := time.Parse(time.RFC3339, st.Session.ServerTime); err == nil {
                                now = t
                        }
                }
                if st.Session.ExpiresAt != "" {
                        if exp, err := time.Parse(time.RFC3339, st.Session.ExpiresAt); err == nil {
                                sec := int64(exp.Sub(now).Seconds())
                                if sec < 0 {
                                        sec = 0
                                }
                                view.SecondsRemaining = &sec
                        }
                }
                if !st.Session.Unlimited {
                        if rem, err := strconv.ParseInt(st.Session.EligibleRemainingBytes, 10, 64); err == nil {
                                if rem < 0 {
                                        rem = 0
                                }
                                view.BytesRemaining = &rem
                        }
                }
        }
        w.Header().Set("Content-Type", "application/captive+json")
        w.WriteHeader(http.StatusOK)
        if r.Method == http.MethodHead {
                return
        }
        _ = json.NewEncoder(w).Encode(view)
}

// portalConfigView is the ordered branding block (verified field order).
type portalConfigView struct {
        Title           string `json:"title"`
        ReminderEnabled bool   `json:"reminder_enabled"`
        ReminderText    string `json:"reminder_text"`
        AudioURL        string `json:"audio_url"`
        AudioAutoplay   bool   `json:"audio_autoplay"`
        Theme           string `json:"theme"`
        SupportWhatsApp string `json:"support_whatsapp,omitempty"`
        SupportEmail    string `json:"support_email,omitempty"`
}

// portalConfig renders the branding block.
func (s *Server) portalConfig(w http.ResponseWriter) {
        p := s.Engine.Entity().Settings.Portal
        writeJSON(w, http.StatusOK, portalConfigView{
                Title: p.Title, ReminderEnabled: p.ReminderEnabled, ReminderText: p.ReminderText,
                AudioURL: p.AudioURL, AudioAutoplay: p.AudioAutoplay, Theme: p.Theme,
                SupportWhatsApp: p.SupportWhatsApp, SupportEmail: p.SupportEmail,
        })
}

func (s *Server) authEndpoint(w http.ResponseWriter, r *http.Request, op string) {
        var body authBody
        if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
                apiError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        mac, ip, clientIP := s.resolveDevice(r)
        req := &engine.AuthRequest{
                Kind: body.Kind, Code: body.Code, Username: body.Username, Password: body.Password,
                BindingCode: body.BindingCode, RequestID: body.RequestID, SwitchID: body.SwitchID,
                ConfirmSwitch: body.ConfirmSwitch, MAC: mac, IP: ip, ClientIP: clientIP,
        }
        var res *engine.AuthResult
        req.IsLogin = op != "preview"
        switch op {
        case "preview":
                res = s.Engine.Preview(req)
        case "login":
                res = s.Engine.Login(req)
        case "resume":
                res = s.Engine.Resume(req)
        }
        status := res.Status
        if status == 0 {
                status = http.StatusOK
        }
        writeJSON(w, status, res.Payload)
}

func (s *Server) disconnect(w http.ResponseWriter, r *http.Request) {
        var body struct {
                Scope  string `json:"scope"`
                NodeID string `json:"node_id"`
        }
        _ = json.NewDecoder(r.Body).Decode(&body)
        mac, _, _ := s.resolveDevice(r)
        sess, err := s.Engine.Store.ActiveSessionByMAC(mac)
        if err != nil {
                apiError(w, http.StatusUnauthorized, "active_session_required")
                return
        }
        if body.Scope != "all" && body.Scope != "device" {
                body.Scope = "all"
        }
        writeJSON(w, http.StatusOK, s.Engine.Disconnect(sess, body.Scope, body.NodeID))
}

var deviceTypes = map[string]bool{
        "mobile": true, "tablet": true, "pc": true, "laptop": true, "tv": true, "other": true,
}

// deviceJSON is one slot in the devices payload.
type deviceJSON struct {
        ID          string `json:"id"`
        DeviceMAC   string `json:"device_mac"`
        Name        string `json:"name"`
        DeviceType  string `json:"device_type"`
        DeviceRole  string `json:"device_role"`
        Bound       bool   `json:"bound"`
        BindingCode string `json:"binding_code"`
        Current     bool   `json:"current"`
        Online      bool   `json:"online"`
}

type devicesPayload struct {
        DeviceRole           string       `json:"device_role"`
        CanManageDevices     bool         `json:"can_manage_devices"`
        ReadOnly             bool         `json:"read_only,omitempty"`
        Devices              []deviceJSON `json:"devices"`
        MaxRegisteredDevices int          `json:"max_registered_devices"`
        RegisteredDevices    int          `json:"registered_devices"`
        AvailableSlots       int          `json:"available_slots"`
}

func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

var nameMax = 80

func (s *Server) devicesView(c *store.Customer, currentMAC string) *devicesPayload {
        slots, _ := s.Engine.Store.CustomerDevices(c.ID)
        out := []deviceJSON{}
        for _, d := range slots {
                code := ""
                if d.BindingCode != nil {
                        code = *d.BindingCode
                }
                name := ""
                if d.Label != nil {
                        name = *d.Label
                }
                bound := d.DeviceMAC != ""
                online := false
                if bound {
                        if _, err := s.Engine.Store.ActiveSessionByMAC(d.DeviceMAC); err == nil {
                                online = true
                        }
                }
                out = append(out, deviceJSON{
                        ID: d.ID, DeviceMAC: d.DeviceMAC, Name: name, DeviceType: d.DeviceType,
                        DeviceRole: d.Role, Bound: bound, BindingCode: code,
                        Current: bound && d.DeviceMAC == currentMAC, Online: online,
                })
        }
        role := "secondary"
        if slot, err := s.Engine.Store.DeviceByMAC(c.ID, currentMAC); err == nil {
                role = slot.Role
        }
        registered := len(out)
        return &devicesPayload{
                DeviceRole:           role,
                CanManageDevices:     role == "primary",
                Devices:              out,
                MaxRegisteredDevices: c.MaxDevices,
                RegisteredDevices:    registered,
                AvailableSlots:       c.MaxDevices - registered,
        }
}

func (s *Server) devicesDispatch(w http.ResponseWriter, r *http.Request, target string) {
        mac, _, _ := s.resolveDevice(r)
        sess, err := s.Engine.Store.ActiveSessionByMAC(mac)
        var cust *store.Customer
        readOnly := false
        if err == nil && sess.PrincipalKind == "customer" {
                cust, err = s.Engine.Store.CustomerByID(sess.PrincipalID)
        } else if err != nil && target == "" && r.Method == http.MethodGet {
                if custID, ok := s.Engine.ActiveAccountView(mac); ok {
                        cust, err = s.Engine.Store.CustomerByID(custID)
                        readOnly = err == nil
                }
        }
        if cust == nil || err != nil {
                apiError(w, http.StatusUnauthorized, "active_session_required")
                return
        }
        view := s.devicesView(cust, mac)
        if readOnly {
                view.CanManageDevices = false
                view.ReadOnly = true
        }
        primary := !readOnly && view.DeviceRole == "primary"

        switch {
        case target == "" && r.Method == http.MethodGet:
                writeJSON(w, http.StatusOK, view)
        case target == "" && r.Method == http.MethodPost:
                if !primary {
                        apiError(w, http.StatusForbidden, "primary_device_required")
                        return
                }
                var body struct {
                        Name       string `json:"name"`
                        DeviceType string `json:"device_type"`
                }
                if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
                        apiError(w, http.StatusBadRequest, "invalid_input")
                        return
                }
                if utf16Len(body.Name) > nameMax {
                        apiError(w, http.StatusBadRequest, "invalid_name")
                        return
                }
                if !deviceTypes[body.DeviceType] {
                        body.DeviceType = "mobile"
                }
                if view.AvailableSlots <= 0 {
                        apiError(w, http.StatusForbidden, "registered_device_limit")
                        return
                }
                if _, err := s.Engine.Store.CreateDeviceSlot(cust.ID, body.Name, body.DeviceType, s.Engine.Now()); err != nil {
                        apiError(w, http.StatusBadRequest, "invalid_input")
                        return
                }
                writeJSON(w, http.StatusOK, s.devicesView(cust, mac))
        case strings.HasSuffix(target, "#primary") && r.Method == http.MethodPost:
                if !primary {
                        apiError(w, http.StatusForbidden, "primary_device_required")
                        return
                }
                id := strings.TrimSuffix(target, "#primary")
                if err := s.Engine.Store.PromoteDeviceSlot(cust.ID, id); err != nil {
                        if errors.Is(err, storeErrDeviceNotBound) {
                                apiError(w, http.StatusConflict, "device_not_bound")
                                return
                        }
                        apiError(w, http.StatusNotFound, "device_not_found")
                        return
                }
                writeJSON(w, http.StatusOK, s.devicesView(cust, mac))
        case strings.HasSuffix(target, "#unbind") && r.Method == http.MethodPost:
                if !primary {
                        apiError(w, http.StatusForbidden, "primary_device_required")
                        return
                }
                // verified live: the portal always routes device removal to the dashboard
                apiError(w, http.StatusForbidden, "manage_in_dashboard")
        case target != "" && r.Method == http.MethodPatch:
                if !primary {
                        apiError(w, http.StatusForbidden, "primary_device_required")
                        return
                }
                var body struct {
                        Name       string `json:"name"`
                        DeviceType string `json:"device_type"`
                }
                if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
                        apiError(w, http.StatusBadRequest, "invalid_input")
                        return
                }
                if utf16Len(body.Name) > nameMax || body.Name == "" {
                        apiError(w, http.StatusBadRequest, "invalid_name")
                        return
                }
                if !deviceTypes[body.DeviceType] {
                        apiError(w, http.StatusBadRequest, "invalid_input")
                        return
                }
                if _, err := s.Engine.Store.DeviceByID(target); err != nil {
                        apiError(w, http.StatusNotFound, "device_not_found")
                        return
                }
                _ = s.Engine.Store.RenameDeviceSlot(target, body.Name, body.DeviceType)
                writeJSON(w, http.StatusOK, s.devicesView(cust, mac))
        default:
                apiError(w, http.StatusNotFound, "not_found")
        }
}

// sentinel errors mirrored from the store layer.
var (
        storeErrDeviceNotBound    = store.ErrDeviceNotBound
        storeErrManageInDashboard = store.ErrManageInDashboard
)
