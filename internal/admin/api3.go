package admin

import (
        "net/http"
        "os"
        "path/filepath"
        "runtime"
        "strconv"
        "strings"
        "time"

        "bago/internal/config"
        "bago/internal/store"
)

// --- system -------------------------------------------------------------

func (s *Server) systemStatus(w http.ResponseWriter, r *http.Request) {
        now := time.Now()
        eng := s.Engine
        type hostView struct {
                GoHeapMB      float64 `json:"go_heap_mb"`
                MemTotalMB    int64   `json:"mem_total_mb"`
                MemAvailableMB int64  `json:"mem_available_mb"`
                Load1m        float64 `json:"load_1m,omitempty"`
                DataFreeMB    int64   `json:"data_free_mb"`
        }
        type engineView struct {
                Ready          bool   `json:"ready"`
                ClockSynced    bool   `json:"clock_synced"`
                ActiveSessions int    `json:"active_sessions"`
                MaxSessions    int    `json:"max_sessions"`
                LastFlush      string `json:"last_flush"`
                Entity         string `json:"entity"`
        }
        host := hostView{
                GoHeapMB:       float64(allocMB()),
                MemTotalMB:     memTotalMB(),
                MemAvailableMB: memAvailableMB(),
                DataFreeMB:     dataFreeMB(s.Cfg),
        }
        if !eng.Plat.IsMock() {
                host.Load1m = load1m()
        }
        writeJSON(w, http.StatusOK, map[string]any{
                "engine": engineView{
                        Ready: eng.Ready, ClockSynced: eng.ClockSynced(),
                        ActiveSessions: eng.ActiveSessionsCount(), MaxSessions: s.Cfg.Network.MaxSessions,
                        LastFlush: eng.LastFlush().UTC().Format(time.RFC3339Nano),
                        Entity:   eng.Entity().Name,
                },
                "host":           host,
                "pending_ops":    eng.Store.OutboxLen(),
                "sync":           map[string]any{"mode": "offline"},
                "uptime_seconds": int(now.Sub(eng.StartedAt()).Seconds()),
        })
}

func (s *Server) systemSync(w http.ResponseWriter, r *http.Request) {
        // offline router: the sync cycle is a no-op
        writeJSON(w, http.StatusOK, map[string]any{"applied": true, "saved": true})
}

func (s *Server) modes(w http.ResponseWriter, r *http.Request) {
        writeJSON(w, http.StatusOK, map[string]any{
                "fas_url":   s.Cfg.Cloud.FasURL,
                "local":     true,
                "local_fas": false,
        })
}

// --- finance ------------------------------------------------------------

func (s *Server) financeGet(w http.ResponseWriter, r *http.Request) {
        now := s.Engine.Now()
        entries, _ := s.Engine.Store.ListFinanceEntries(now)
        recurring, _ := s.Engine.Store.ListRecurring()
        if entries == nil {
                entries = []store.FinanceEntry{}
        }
        if recurring == nil {
                recurring = []store.RecurringCost{}
        }
        writeJSON(w, http.StatusOK, map[string]any{
                "currency":  s.Engine.Entity().Currency,
                "entries":   financeEntriesJSON(entries),
                "recurring": recurringJSON(recurring),
                "today":     now.In(s.Engine.Entity().Location()).Format("2006-01-02"),
        })
}

type financeEntryJSON struct {
        ID         string `json:"id"`
        Direction  string `json:"direction"`
        Category   string `json:"category"`
        AmountMinor int   `json:"amount_minor"`
        Day        string `json:"day"`
        Note       string `json:"note"`
        CreatedAt  string `json:"created_at"`
}

func recurringJSON(in []store.RecurringCost) []store.RecurringJSON {
	out := []store.RecurringJSON{}
	for _, r := range in {
		out = append(out, store.RecurringJSON{ID: r.ID, Category: r.Category, Name: r.Name,
			AmountMinor: r.AmountMinor, StartsOn: r.StartsOn, EndsOn: r.EndsOn,
			CreatedAt: time.Unix(r.CreatedAt, 0).UTC().Format(time.RFC3339)})
	}
	return out
}

func financeEntriesJSON(in []store.FinanceEntry) []financeEntryJSON {
        out := []financeEntryJSON{}
        for _, e := range in {
                out = append(out, financeEntryJSON{ID: e.ID, Direction: e.Direction, Category: e.Category,
                        AmountMinor: e.AmountMinor, Day: e.Day, Note: e.Note,
                        CreatedAt: time.Unix(e.CreatedAt, 0).UTC().Format(time.RFC3339)})
        }
        return out
}

func (s *Server) financeEntryCreate(w http.ResponseWriter, r *http.Request) {
        var body struct {
                Direction  string `json:"direction"`
                Category   string `json:"category"`
                AmountMinor int   `json:"amount_minor"`
                Day         string `json:"day"`
                Note        string `json:"note"`
        }
        if err := decodeBody(r, &body); err != nil || body.AmountMinor <= 0 {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        id, err := s.Engine.Store.CreateFinanceEntry(body.Direction, body.Category, body.AmountMinor, body.Day, body.Note, s.Engine.Now())
        if err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        writeJSON(w, http.StatusOK, map[string]any{"applied": true, "result": map[string]string{"id": id}, "saved": true})
}

func (s *Server) financeEntryDelete(w http.ResponseWriter, r *http.Request, id string) {
        if err := s.Engine.Store.DeleteFinanceEntry(id); err != nil {
                writeJSONError(w, http.StatusNotFound, "not_found")
                return
        }
        writeJSON(w, http.StatusOK, map[string]bool{"applied": true, "saved": true})
}

func (s *Server) financeRecurringCreate(w http.ResponseWriter, r *http.Request) {
        var body struct {
                Category    string `json:"category"`
                Name        string `json:"name"`
                AmountMinor int    `json:"amount_minor"`
                StartsOn    string `json:"starts_on"`
        }
        if err := decodeBody(r, &body); err != nil || body.AmountMinor <= 0 {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        id, err := s.Engine.Store.CreateRecurring(body.Category, body.AmountMinor, body.StartsOn, s.Engine.Now())
        if err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        writeJSON(w, http.StatusOK, map[string]any{"applied": true, "result": map[string]string{"id": id}, "saved": true})
}

func (s *Server) financeRecurringEnd(w http.ResponseWriter, r *http.Request, id string) {
        var body struct {
                EndsOn string `json:"ends_on"`
        }
        if err := decodeBody(r, &body); err != nil || body.EndsOn == "" {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        if err := s.Engine.Store.EndRecurring(id, body.EndsOn); err != nil {
                writeJSONError(w, http.StatusNotFound, "not_found")
                return
        }
        writeJSON(w, http.StatusOK, map[string]bool{"applied": true, "saved": true})
}

// --- designs & assets ----------------------------------------------------

func (s *Server) designsGet(w http.ResponseWriter, r *http.Request) {
        designs, err := s.Engine.Store.GetDesigns()
        if err != nil {
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        writeJSON(w, http.StatusOK, map[string]any{"designs": designs})
}

func (s *Server) designPut(w http.ResponseWriter, r *http.Request, pkgKey string) {
        var body map[string]any
        if err := decodeBody(r, &body); err != nil {
                // verified live: empty/non-JSON body → invalid_design
                writeJSONError(w, http.StatusBadRequest, "invalid_design")
                return
        }
        if pkgKey == "default" || pkgKey == "" {
                pkgKey = ""
        }
        if len(body) == 0 {
                // {} resets the package to the default design (verified live)
                if pkgKey != "" {
                        _ = s.Engine.Store.ResetDesign(pkgKey)
                }
                writeJSON(w, http.StatusOK, map[string]bool{"saved": true})
                return
        }
        if !validDesign(body) {
                writeJSONError(w, http.StatusBadRequest, "invalid_design")
                return
        }
        if err := s.Engine.Store.PutDesign(pkgKey, body, s.Engine.Now()); err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_design")
                return
        }
        writeJSON(w, http.StatusOK, map[string]bool{"saved": true})
}

func validDesign(d map[string]any) bool {
        if _, ok := d["tpl"].(string); !ok {
                return false
        }
        return true
}

func (s *Server) assetPost(w http.ResponseWriter, r *http.Request) {
        var body struct {
                Data string `json:"data"`
        }
        if err := decodeBody(r, &body); err != nil || !strings.HasPrefix(body.Data, "data:") {
                writeJSONError(w, http.StatusBadRequest, "invalid_image")
                return
        }
        id, size, err := s.Engine.Store.SaveAsset(body.Data)
        if err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_image")
                return
        }
        writeJSON(w, http.StatusOK, map[string]any{"id": id, "saved": true, "size": size})
}

func (s *Server) assetGet(w http.ResponseWriter, r *http.Request, id string) {
        path, err := s.Engine.Store.AssetPath(id)
        if err != nil {
                bareNotFound(w)
                return
        }
        // verified live: stored design images are immutable
        w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
        switch strings.ToLower(filepath.Ext(path)) {
        case ".png":
                w.Header().Set("Content-Type", "image/png")
        case ".jpg":
                w.Header().Set("Content-Type", "image/jpeg")
        case ".webp":
                w.Header().Set("Content-Type", "image/webp")
        }
        http.ServeFile(w, r, path)
}

// --- admins --------------------------------------------------------------

func (s *Server) adminsList(w http.ResponseWriter, r *http.Request) {
        admins, err := s.Engine.Store.ListAdmins()
        if err != nil {
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        out := []adminJSON{}
        for i := range admins {
                out = append(out, adminToJSON(&admins[i]))
        }
        writeJSON(w, http.StatusOK, out)
}

func (s *Server) adminCreate(w http.ResponseWriter, r *http.Request) {
        var body struct {
                Username string `json:"username"`
                Password string `json:"password"`
                Role     string `json:"role"`
        }
        if err := decodeBody(r, &body); err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        if store.Rank(body.Role) == 0 || len(body.Password) < 8 || len(body.Password) > 72 {
                writeJSONError(w, http.StatusBadRequest, "invalid_password")
                return
        }
        hash, err := hashPassword(body.Password)
        if err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_password")
                return
        }
        id, err := s.Engine.Store.CreateAdmin(body.Username, hash, body.Role, s.Engine.Now())
        if err != nil {
                writeJSONError(w, http.StatusConflict, "already_exists")
                return
        }
        writeJSON(w, http.StatusOK, map[string]any{"id": id, "saved": true})
}

func (s *Server) adminPatch(w http.ResponseWriter, r *http.Request, id string) {
        var body struct {
                Active bool `json:"active"`
        }
        if err := decodeBody(r, &body); err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        target, err := s.Engine.Store.AdminByID(id)
        if err != nil {
                writeJSONError(w, http.StatusNotFound, "not_found")
                return
        }
        me := r.Context().Value(ctxAdmin).(*store.Admin)
        if target.ID == me.ID && !body.Active && target.Role == "owner" {
                writeJSONError(w, http.StatusConflict, "cannot_demote_self")
                return
        }
        if err := s.Engine.Store.SetAdminActive(id, body.Active); err != nil {
                writeJSONError(w, http.StatusNotFound, "not_found")
                return
        }
        writeJSON(w, http.StatusOK, map[string]bool{"saved": true})
}

// --- portal branding & family filter -------------------------------------

// portalConfigView is the ordered branding block (verified field order).
type portalConfigView struct {
        Title           string `json:"title"`
        ReminderEnabled bool   `json:"reminder_enabled"`
        ReminderText    string `json:"reminder_text"`
        AudioURL        string `json:"audio_url"`
        AudioAutoplay   bool   `json:"audio_autoplay"`
        Theme           string `json:"theme"`
        SupportWhatsApp string `json:"support_whatsapp"`
        SupportEmail    string `json:"support_email"`
}

func (s *Server) portalGet(w http.ResponseWriter, r *http.Request) {
        p := s.Engine.Entity().Settings.Portal
        writeJSON(w, http.StatusOK, portalConfigView{
                Title: p.Title, ReminderEnabled: p.ReminderEnabled, ReminderText: p.ReminderText,
                AudioURL: p.AudioURL, AudioAutoplay: p.AudioAutoplay, Theme: p.Theme,
                SupportWhatsApp: p.SupportWhatsApp, SupportEmail: p.SupportEmail,
        })
}

func (s *Server) portalPut(w http.ResponseWriter, r *http.Request) {
        var body struct {
                Title           string `json:"title"`
                ReminderEnabled bool   `json:"reminder_enabled"`
                ReminderText    string `json:"reminder_text"`
                AudioURL        string `json:"audio_url"`
                AudioAutoplay   bool   `json:"audio_autoplay"`
                Theme           string `json:"theme"`
                SupportWhatsApp string `json:"support_whatsapp"`
                SupportEmail    string `json:"support_email"`
        }
        if err := decodeBody(r, &body); err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        body.Title = strings.TrimSpace(body.Title)
        body.ReminderText = strings.TrimSpace(body.ReminderText)
        body.SupportWhatsApp = strings.TrimSpace(body.SupportWhatsApp)
        body.SupportEmail = strings.TrimSpace(body.SupportEmail)
        if len(body.Title) > 120 || len(body.ReminderText) > 600 || len(body.SupportWhatsApp) > 40 || len(body.SupportEmail) > 120 {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        if body.SupportEmail != "" && !strings.Contains(body.SupportEmail, "@") {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        if body.Theme == "" {
                body.Theme = "modern-indigo"
        }
        ent := s.Engine.Entity()
        ent.Settings.Portal = store.PortalSettings{
                Title: body.Title, ReminderEnabled: body.ReminderEnabled, ReminderText: body.ReminderText,
                AudioURL: body.AudioURL, AudioAutoplay: body.AudioAutoplay, Theme: body.Theme,
                SupportWhatsApp: body.SupportWhatsApp, SupportEmail: body.SupportEmail,
        }
        if err := s.Engine.Store.SaveSettings(ent.Settings); err != nil {
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        s.Engine.ReloadEntity()
        result := portalConfigView{
                Title: body.Title, ReminderEnabled: body.ReminderEnabled, ReminderText: body.ReminderText,
                AudioURL: body.AudioURL, AudioAutoplay: body.AudioAutoplay, Theme: body.Theme,
                SupportWhatsApp: body.SupportWhatsApp, SupportEmail: body.SupportEmail,
        }
        writeJSON(w, http.StatusOK, map[string]any{"applied": true, "result": result, "saved": true})
}

func (s *Server) familyGet(w http.ResponseWriter, r *http.Request) {
        f := s.Engine.Entity().Settings.Family
        writeJSON(w, http.StatusOK, map[string]any{"enabled": f.Enabled, "provider": f.Provider})
}

func (s *Server) familyPut(w http.ResponseWriter, r *http.Request) {
        var body struct {
                Enabled  bool   `json:"enabled"`
                Provider string `json:"provider"`
        }
        if err := decodeBody(r, &body); err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        if body.Enabled && !familyProviderValid(body.Provider) {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        ent := s.Engine.Entity()
        ent.Settings.Family = store.FamilySettings{Enabled: body.Enabled, Provider: body.Provider}
        if err := s.Engine.Store.SaveSettings(ent.Settings); err != nil {
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        s.Engine.ReloadEntity()
        _ = s.Engine.Plat.ApplyFamilyFilter(r.Context(), body.Enabled, body.Provider)
        writeJSON(w, http.StatusOK, map[string]any{
                "applied": true, "result": map[string]any{"enabled": body.Enabled, "provider": body.Provider}, "saved": true})
}

// --- host helpers --------------------------------------------------------

func allocMB() float64 {
        var ms runtime.MemStats
        runtime.ReadMemStats(&ms)
        return float64(ms.Alloc) / 1024 / 1024
}

func memTotalMB() int64 {
        raw, err := os.ReadFile("/proc/meminfo")
        if err != nil {
                return 0
        }
        for _, line := range strings.Split(string(raw), "\n") {
                if strings.HasPrefix(line, "MemTotal:") {
                        fields := strings.Fields(line)
                        if len(fields) >= 2 {
                                kb, _ := strconv.ParseInt(fields[1], 10, 64)
                                return kb / 1024
                        }
                }
        }
        return 0
}

func memAvailableMB() int64 {
        raw, err := os.ReadFile("/proc/meminfo")
        if err != nil {
                return 0
        }
        for _, line := range strings.Split(string(raw), "\n") {
                if strings.HasPrefix(line, "MemAvailable:") {
                        fields := strings.Fields(line)
                        if len(fields) >= 2 {
                                kb, _ := strconv.ParseInt(fields[1], 10, 64)
                                return kb / 1024
                        }
                }
        }
        return 0
}

func load1m() float64 {
        raw, err := os.ReadFile("/proc/loadavg")
        if err != nil {
                return 0
        }
        fields := strings.Fields(string(raw))
        if len(fields) >= 1 {
                v, _ := strconv.ParseFloat(fields[0], 64)
                return v
        }
        return 0
}

func dataFreeMB(cfg *config.NodeConfig) int64 {
        if cfg.DataDir == "" {
                return 0
        }
        st, err := statFS(cfg.DataDir)
        if err != nil {
                return 0
        }
        return int64(st.Bavail) * int64(st.Bsize) / 1024 / 1024
}

var _ = os.Getenv
