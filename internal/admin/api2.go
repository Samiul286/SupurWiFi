package admin

import (
        "encoding/json"
        "errors"
        "net/http"
        "strconv"
        "strings"
        "time"

        "bago/internal/engine"
        "bago/internal/store"
)

func decodeBody(r *http.Request, v any) error {
        if r.Body == nil {
                return errors.New("empty body")
        }
        return json.NewDecoder(r.Body).Decode(v)
}

// --- packages -----------------------------------------------------------

func (s *Server) packagesList(w http.ResponseWriter, r *http.Request) {
        all := r.URL.Query().Get("archived") == "1"
        pkgs, err := s.Engine.Store.ListPackages(all)
        if err != nil {
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        if pkgs == nil {
                pkgs = []store.PackageJSON{}
        }
        writeJSON(w, http.StatusOK, pkgs)
}

func packageBodyToJSON(body store.PackageJSON) store.PackageJSON { return body }

func (s *Server) packageCreate(w http.ResponseWriter, r *http.Request) {
        var body store.PackageJSON
        if err := decodeBody(r, &body); err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        created, err := s.Engine.Store.CreatePackage(body)
        switch {
        case errors.Is(err, store.ErrExists):
                writeJSONError(w, http.StatusConflict, "already_exists")
                return
        case err != nil && err.Error() == "invalid_package_name":
                writeJSONError(w, http.StatusBadRequest, "invalid_package_name")
                return
        case err != nil:
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        writeJSON(w, http.StatusOK, map[string]any{"applied": true, "result": created, "saved": true})
}

func (s *Server) packageUpdate(w http.ResponseWriter, r *http.Request, idStr string) {
        id, _ := strconv.Atoi(idStr)
        var body store.PackageJSON
        if err := decodeBody(r, &body); err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        updated, err := s.Engine.Store.UpdatePackage(id, body)
        switch {
        case errors.Is(err, store.ErrExists):
                writeJSONError(w, http.StatusConflict, "already_exists")
                return
        case errors.Is(err, store.ErrNotFound):
                writeJSONError(w, http.StatusNotFound, "package_not_found")
                return
        case err != nil && err.Error() == "invalid_package_name":
                writeJSONError(w, http.StatusBadRequest, "invalid_package_name")
                return
        case err != nil:
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        s.Engine.Recheck()
        writeJSON(w, http.StatusOK, map[string]any{"applied": true, "result": updated, "saved": true})
}

// --- batches ------------------------------------------------------------

type batchJSON struct {
        ID           int    `json:"id"`
        PackageID    int    `json:"package_id"`
        Name         string `json:"name"`
        VoucherCount int    `json:"voucher_count"`
        PriceMinor   int    `json:"price_minor"`
        Active       bool   `json:"active"`
        Archived     bool   `json:"archived"`
        CreatedAt    string `json:"created_at"`
        UsedCount    int    `json:"used_count"`
        CostMinor    int    `json:"cost_minor"`
}

func batchToJSON(b *store.Batch, nano bool) batchJSON {
        ts := b.CreatedAt
        if nano && b.CreatedAtNano != nil {
                ts = *b.CreatedAtNano
        }
        return batchJSON{ID: b.ID, PackageID: b.PackageID, Name: b.Name, VoucherCount: b.VoucherCount,
                PriceMinor: b.PriceMinor, Active: b.Active, Archived: b.Archived,
                CreatedAt: time.Unix(ts, 0).UTC().Format(time.RFC3339), UsedCount: b.UsedCount, CostMinor: b.CostMinor}
}

func (s *Server) batchesList(w http.ResponseWriter, r *http.Request) {
        all := r.URL.Query().Get("archived") == "1"
        batches, err := s.Engine.Store.ListBatches(all)
        if err != nil {
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        out := []batchJSON{}
        for i := range batches {
                out = append(out, batchToJSON(&batches[i], false))
        }
        writeJSON(w, http.StatusOK, out)
}

func (s *Server) batchCreate(w http.ResponseWriter, r *http.Request) {
        var body struct {
                PackageID int    `json:"package_id"`
                Name      string `json:"name"`
                Count     int    `json:"count"`
                CodeLength int   `json:"code_length"`
                ValidDays int    `json:"valid_days"`
                Cost      *struct {
                        AmountMinor int    `json:"amount_minor"`
                        Category     string `json:"category"`
                } `json:"cost"`
        }
        if err := decodeBody(r, &body); err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        if body.Count < 1 || body.Count > 1000 || body.CodeLength < 4 || body.CodeLength > 16 {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        pkg, err := s.Engine.Store.PackageByID(body.PackageID)
        if err != nil {
                writeJSONError(w, http.StatusNotFound, "package_not_found")
                return
        }
        now := s.Engine.Now()
        batch, briefs, _, err := s.Engine.Store.CreateBatch(pkg, body.Name, body.Count, body.CodeLength,
                body.ValidDays, costAmount(body), costCategory(body), now)
        if err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        if body.Cost != nil && body.Cost.AmountMinor > 0 {
                day := now.In(s.Engine.Entity().Location()).Format("2006-01-02")
                if _, err := s.Engine.Store.AddBatchCost(batch, body.Cost.AmountMinor, costCategory(body), "", day, now); err != nil {
                        batch.CostError = err.Error()
                }
        }
        fresh, _ := s.Engine.Store.BatchByID(batch.ID)
        writeJSON(w, http.StatusOK, map[string]any{
                "applied": true,
                "result":  map[string]any{"batch": batchToJSONnano(fresh, now), "vouchers": briefs},
                "saved":   true,
        })
}

func costAmount(body struct {
        PackageID int    `json:"package_id"`
        Name      string `json:"name"`
        Count     int    `json:"count"`
        CodeLength int   `json:"code_length"`
        ValidDays int    `json:"valid_days"`
        Cost      *struct {
                AmountMinor int    `json:"amount_minor"`
                Category     string `json:"category"`
        } `json:"cost"`
}) int {
        if body.Cost == nil {
                return 0
        }
        return body.Cost.AmountMinor
}

func costCategory(body struct {
        PackageID int    `json:"package_id"`
        Name      string `json:"name"`
        Count     int    `json:"count"`
        CodeLength int   `json:"code_length"`
        ValidDays int    `json:"valid_days"`
        Cost      *struct {
                AmountMinor int    `json:"amount_minor"`
                Category     string `json:"category"`
        } `json:"cost"`
}) string {
        if body.Cost == nil || body.Cost.Category == "" {
                return "printing"
        }
        return body.Cost.Category
}

func batchToJSONnano(b *store.Batch, now time.Time) batchJSON {
        j := batchToJSON(b, false)
        j.CreatedAt = now.UTC().Format(time.RFC3339Nano)
        return j
}

func (s *Server) batchCodes(w http.ResponseWriter, r *http.Request, idStr string) {
        id, _ := strconv.Atoi(idStr)
        briefs, err := s.Engine.Store.BatchCodes(id)
        if err != nil {
                writeJSONError(w, http.StatusNotFound, "batch_not_found")
                return
        }
        writeJSON(w, http.StatusOK, briefs)
}

func (s *Server) batchArchive(w http.ResponseWriter, r *http.Request, idStr string) {
        id, _ := strconv.Atoi(idStr)
        var body struct {
                Archived bool `json:"archived"`
        }
        if err := decodeBody(r, &body); err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        if _, err := s.Engine.Store.BatchByID(id); err != nil {
                writeJSONError(w, http.StatusNotFound, "batch_not_found")
                return
        }
        _, _ = s.Engine.Store.Core.Exec(`update voucher_batch set archived = ? where id = ?`, body.Archived, id)
        writeJSON(w, http.StatusOK, map[string]any{"applied": true, "saved": true})
}

func (s *Server) batchDelete(w http.ResponseWriter, r *http.Request, idStr string) {
        id, err := strconv.Atoi(idStr)
        if err != nil || id <= 0 {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        voucherIDs, err := s.Engine.Store.DeleteBatch(id)
        if err != nil {
                if err == store.ErrNotFound {
                        writeJSONError(w, http.StatusNotFound, "batch_not_found")
                        return
                }
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        closed := 0
        if len(voucherIDs) > 0 {
                vset := make(map[string]bool, len(voucherIDs))
                for _, vid := range voucherIDs {
                        vset[vid] = true
                }
                now := s.Engine.Now()
                if active, err := s.Engine.Store.ActiveSessions(); err == nil {
                        for _, sess := range active {
                                if sess.PrincipalKind == "voucher" && vset[sess.PrincipalID] {
                                        s.Engine.CloseSession(sess, "revoked", now)
                                        closed++
                                }
                        }
                }
        }
        writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "saved": true, "closed_sessions": closed})
}

func (s *Server) batchCost(w http.ResponseWriter, r *http.Request, idStr string) {
        id, _ := strconv.Atoi(idStr)
        var body struct {
                AmountMinor int    `json:"amount_minor"`
                Category     string `json:"category"`
                Note         string `json:"note"`
        }
        if err := decodeBody(r, &body); err != nil || body.AmountMinor <= 0 {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        batch, err := s.Engine.Store.BatchByID(id)
        if err != nil {
                writeJSONError(w, http.StatusNotFound, "batch_not_found")
                return
        }
        now := s.Engine.Now()
        day := now.In(s.Engine.Entity().Location()).Format("2006-01-02")
        entryID, err := s.Engine.Store.AddBatchCost(batch, body.AmountMinor, body.Category, body.Note, day, now)
        if err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        writeJSON(w, http.StatusOK, map[string]any{"applied": true, "result": map[string]string{"id": entryID}, "saved": true})
}

// --- vouchers -----------------------------------------------------------

func (s *Server) vouchersList(w http.ResponseWriter, r *http.Request) {
        q := r.URL.Query()
        query := q.Get("q")
        if len(query) > 0 && len(query) < 3 {
                writeJSON(w, http.StatusOK, []store.VoucherRow{})
                return
        }
        batchID, _ := strconv.Atoi(q.Get("batch"))
        limit, _ := strconv.Atoi(q.Get("limit"))
        rows, err := s.Engine.Store.SearchVouchers(query, batchID, limit, s.Engine.Now())
        if err != nil {
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        writeJSON(w, http.StatusOK, rows)
}

func (s *Server) voucherStatus(w http.ResponseWriter, r *http.Request, id string) {
        var body struct {
                Status string `json:"status"`
        }
        if err := decodeBody(r, &body); err != nil ||
                (body.Status != "ready" && body.Status != "paused" && body.Status != "revoked") {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        if err := s.Engine.Store.SetVoucherStatus(id, body.Status); err != nil {
                writeJSONError(w, http.StatusNotFound, "voucher_not_found")
                return
        }
        s.Engine.Recheck()
        writeJSON(w, http.StatusOK, map[string]bool{"applied": true, "saved": true})
}

func (s *Server) voucherResetDevice(w http.ResponseWriter, r *http.Request, id string) {
        if err := s.Engine.Store.ResetVoucherDevice(id); err != nil {
                writeJSONError(w, http.StatusNotFound, "voucher_not_found")
                return
        }
        s.Engine.Log.Printf("voucher %s device binding cleared", id)
        writeJSON(w, http.StatusOK, map[string]bool{"applied": true, "saved": true})
}

// --- customers ----------------------------------------------------------

type customerJSON struct {
        ID          string             `json:"id"`
        Username    string             `json:"username"`
        DisplayName *string            `json:"display_name"`
        MaxDevices  int                `json:"max_devices"`
        DownloadBps int                `json:"download_bps"`
        UploadBps   int                `json:"upload_bps"`
        Active      bool               `json:"active"`
        Remaining   int64              `json:"remaining_bytes"`
        Unlimited   bool               `json:"unlimited,omitempty"`
        Devices     []map[string]any   `json:"devices"`
        Grants      []grantJSON        `json:"grants"`
        Schedule    []engine.Win       `json:"schedule,omitempty"`
}

type grantJSON struct {
        ID           string `json:"id"`
        CustomerID   string `json:"customer_id"`
        LimitBytes   int64  `json:"limit_bytes"`
        Consumed     int64  `json:"consumed_bytes"`
        StartsAt     string `json:"starts_at"`
        ExpiresAt    string `json:"expires_at"`
        Active       bool   `json:"active"`
        PriceMinor   int    `json:"price_minor"`
}

func (s *Server) customerToJSON(c *store.Customer, now time.Time) customerJSON {
        grants, remaining, _ := s.Engine.ActiveGrantsView(c.ID, now)
        var out []grantJSON
        for _, g := range grants {
                exp := ""
                if g.ExpiresAt > 0 {
                        exp = time.Unix(g.ExpiresAt, 0).UTC().Format(time.RFC3339)
                }
                out = append(out, grantJSON{ID: g.ID, CustomerID: g.CustomerID, LimitBytes: g.LimitBytes,
                        Consumed: g.LocalConsumed + g.OtherConsumed,
                        StartsAt: time.Unix(g.StartsAt, 0).UTC().Format(time.RFC3339),
                        ExpiresAt: exp,
                        Active: g.Active, PriceMinor: g.PriceMinor})
        }
        if out == nil {
                out = []grantJSON{}
        }
        return customerJSON{ID: c.ID, Username: c.Username, DisplayName: c.DisplayName,
                MaxDevices: c.MaxDevices, DownloadBps: c.DownloadBps, UploadBps: c.UploadBps,
                Active: c.Active, Remaining: remaining, Unlimited: engine.GrantsHaveUnlimited(grants), Devices: []map[string]any{}, Grants: out}
}

func (s *Server) customersList(w http.ResponseWriter, r *http.Request) {
        ids := []string{}
        rows, err := s.Engine.Store.Core.Query(`select id from customer_account where deleted = 0 order by rowid desc`)
        if err != nil {
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        for rows.Next() {
                var id string
                _ = rows.Scan(&id)
                ids = append(ids, id)
        }
        rows.Close()
        now := s.Engine.Now()
        out := []customerJSON{}
        for _, id := range ids {
                if c, err := s.Engine.Store.CustomerByID(id); err == nil {
                        cj := s.customerToJSON(c, now)
                        cj.Devices = s.devicesOf(c)
                        out = append(out, cj)
                }
        }
        writeJSON(w, http.StatusOK, out)
}

func (s *Server) devicesOf(c *store.Customer) []map[string]any {
        slots, _ := s.Engine.Store.CustomerDevices(c.ID)
        out := []map[string]any{}
        for _, d := range slots {
                name := ""
                if d.Label != nil {
                        name = *d.Label
                }
                out = append(out, map[string]any{
                        "id": d.ID, "device_mac": d.DeviceMAC, "name": name, "device_type": d.DeviceType,
                        "device_role": d.Role, "bound": d.DeviceMAC != "",
                })
        }
        return out
}

func (s *Server) customerCreate(w http.ResponseWriter, r *http.Request) {
        var body struct {
                Username    string      `json:"username"`
                Password    string      `json:"password"`
                DisplayName *string     `json:"display_name"`
                MaxDevices  int         `json:"max_devices"`
                DownloadBps int         `json:"download_bps"`
                UploadBps   int         `json:"upload_bps"`
                Schedule    []engine.Win `json:"schedule"`
        }
        if err := decodeBody(r, &body); err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        if !store.ValidUsername(body.Username) {
                writeJSONError(w, http.StatusBadRequest, "invalid_username")
                return
        }
        if len(body.Password) < 8 || len(body.Password) > 72 {
                writeJSONError(w, http.StatusBadRequest, "invalid_password")
                return
        }
        hash, err := hashPassword(body.Password)
        if err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_password")
                return
        }
        if body.MaxDevices < 1 || body.MaxDevices > 50 {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        sched, _ := json.Marshal(body.Schedule)
        c := &store.Customer{Username: body.Username, DisplayName: body.DisplayName, PasswordHash: hash,
                MaxDevices: body.MaxDevices, DownloadBps: body.DownloadBps, UploadBps: body.UploadBps,
                ScheduleJSON: scheduleString(sched)}
        id, err := s.Engine.Store.CreateCustomer(c)
        if errors.Is(err, store.ErrExists) {
                writeJSONError(w, http.StatusConflict, "already_exists")
                return
        }
        if err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        writeJSON(w, http.StatusOK, map[string]any{"applied": true, "result": map[string]string{"id": id}, "saved": true})
}

func scheduleString(b []byte) string {
        s := string(b)
        if s == "null" || s == "[]" {
                return "null"
        }
        return s
}

func (s *Server) customerUpdate(w http.ResponseWriter, r *http.Request, id string) {
        var body struct {
                Username    string      `json:"username"`
                Password    string      `json:"password"`
                DisplayName *string     `json:"display_name"`
                MaxDevices  int         `json:"max_devices"`
                DownloadBps int         `json:"download_bps"`
                UploadBps   int         `json:"upload_bps"`
                Active      bool        `json:"active"`
                Schedule    []engine.Win `json:"schedule"`
        }
        if err := decodeBody(r, &body); err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        newHash := ""
        if body.Password != "" {
                if len(body.Password) < 8 || len(body.Password) > 72 {
                        writeJSONError(w, http.StatusBadRequest, "invalid_password")
                        return
                }
                newHash, _ = hashPassword(body.Password)
        }
        sched, _ := json.Marshal(body.Schedule)
        c := &store.Customer{Username: body.Username, DisplayName: body.DisplayName,
                MaxDevices: body.MaxDevices, DownloadBps: body.DownloadBps, UploadBps: body.UploadBps,
                Active: body.Active, ScheduleJSON: scheduleString(sched)}
        if err := s.Engine.Store.UpdateCustomer(id, c, newHash); err != nil {
                writeJSONError(w, http.StatusNotFound, "customer_not_found")
                return
        }
        s.Engine.Recheck()
        writeJSON(w, http.StatusOK, map[string]any{"applied": true, "result": map[string]string{"id": id}, "saved": true})
}

func (s *Server) customerDelete(w http.ResponseWriter, r *http.Request, id string) {
        if err := s.Engine.Store.DeleteCustomer(id); err != nil {
                if err == store.ErrNotFound {
                        writeJSONError(w, http.StatusNotFound, "customer_not_found")
                        return
                }
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        closed := 0
        now := s.Engine.Now()
        if active, err := s.Engine.Store.ActiveSessions(); err == nil {
                for _, sess := range active {
                        if sess.PrincipalKind == "customer" && sess.PrincipalID == id {
                                s.Engine.CloseSession(sess, "revoked", now)
                                closed++
                        }
                }
        }
        writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "saved": true, "closed_sessions": closed})
}

func (s *Server) grantCreate(w http.ResponseWriter, r *http.Request, customerID string) {
        var body struct {
                LimitBytes      int64  `json:"limit_bytes"`
                Days            int    `json:"days"`
                DurationSeconds *int64 `json:"duration_seconds"`
                PriceMinor      int    `json:"price_minor"`
        }
        if err := decodeBody(r, &body); err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        if body.LimitBytes < 0 {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        if body.DurationSeconds == nil && body.Days <= 0 {
                writeJSONError(w, http.StatusBadRequest, "invalid_duration")
                return
        }
        if body.DurationSeconds != nil && *body.DurationSeconds < 0 {
                writeJSONError(w, http.StatusBadRequest, "invalid_duration")
                return
        }
        if _, err := s.Engine.Store.CustomerByID(customerID); err != nil {
                writeJSONError(w, http.StatusNotFound, "customer_not_found")
                return
        }
        var (
                id  string
                err error
        )
        if body.DurationSeconds != nil {
                id, err = s.Engine.Store.CreateGrantDuration(customerID, body.LimitBytes, *body.DurationSeconds, body.PriceMinor, s.Engine.Now())
        } else {
                id, err = s.Engine.Store.CreateGrant(customerID, body.LimitBytes, body.Days, body.PriceMinor, s.Engine.Now())
        }
        if err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        writeJSON(w, http.StatusOK, map[string]any{"applied": true, "result": map[string]string{"id": id}, "saved": true})
}

func (s *Server) grantActive(w http.ResponseWriter, r *http.Request, id string) {
        var body struct {
                Active bool `json:"active"`
        }
        if err := decodeBody(r, &body); err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        if err := s.Engine.Store.SetGrantActive(id, body.Active); err != nil {
                writeJSONError(w, http.StatusNotFound, "not_found")
                return
        }
        s.Engine.Recheck()
        writeJSON(w, http.StatusOK, map[string]any{"applied": true, "result": map[string]bool{"active": body.Active}, "saved": true})
}

func (s *Server) devicePrimary(w http.ResponseWriter, r *http.Request, id string) {
        dev, err := s.Engine.Store.DeviceByID(id)
        if err != nil {
                writeJSONError(w, http.StatusNotFound, "device_not_found")
                return
        }
        if err := s.Engine.Store.PromoteDeviceSlot(dev.CustomerID, id); err != nil {
                writeJSONError(w, http.StatusConflict, "device_not_bound")
                return
        }
        writeJSON(w, http.StatusOK, map[string]bool{"applied": true, "saved": true})
}

func (s *Server) deviceUnbind(w http.ResponseWriter, r *http.Request, id string) {
        if err := s.Engine.Store.UnbindDeviceSlot(id, false); err != nil {
                writeJSONError(w, http.StatusNotFound, "device_not_found")
                return
        }
        s.Engine.Recheck()
        writeJSON(w, http.StatusOK, map[string]bool{"applied": true, "saved": true})
}

// --- sessions / restrictions -------------------------------------------

type sessionJSON struct {
        ID            string `json:"id"`
        Kind          string `json:"kind"`
        PrincipalID   string `json:"principal_id"`
        PackageID     *int   `json:"package_id"`
        DeviceMAC     string `json:"device_mac"`
        DeviceIP      string `json:"device_ip"`
        Status        string `json:"status"`
        DownloadBps     int    `json:"download_bps"`
        UploadBps       int    `json:"upload_bps"`
        LiveDownloadBps int    `json:"live_download_bps"`
        LiveUploadBps   int    `json:"live_upload_bps"`
        UploadBytes     int64  `json:"upload_bytes"`
        DownloadBytes   int64  `json:"download_bytes"`
        StartedAt     string `json:"started_at"`
        LastSeenAt    string `json:"last_seen_at"`
        RevisitAt     string `json:"revisit_at"`
        Remaining     int64  `json:"remaining_bytes"`
        Unlimited     bool   `json:"unlimited"`
        Deadline      string `json:"deadline"`
        Name          string `json:"name"`
}

func (s *Server) sessionsList(w http.ResponseWriter, r *http.Request) {
        sessions, err := s.Engine.Store.ActiveSessions()
        if err != nil {
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        now := s.Engine.Now()
        out := []sessionJSON{}
        for _, sess := range sessions {
                liveDown, liveUp := s.Engine.LiveSpeed(sess.ID)
                j := sessionJSON{ID: sess.ID, Kind: sess.PrincipalKind, PrincipalID: sess.PrincipalID,
                        PackageID: sess.PackageID, DeviceMAC: sess.DeviceMAC, DeviceIP: sess.DeviceIP,
                        Status: "active", DownloadBps: sess.DownloadBps, UploadBps: sess.UploadBps,
                        LiveDownloadBps: liveDown, LiveUploadBps: liveUp,
                        UploadBytes: sess.UploadBytes, DownloadBytes: sess.DownloadBytes,
                        StartedAt:   sess.StartedAt.UTC().Format(time.RFC3339Nano),
                        LastSeenAt:  sess.LastSeenAt.UTC().Format(time.RFC3339Nano),
                        RevisitAt:   sess.RevisitAt.UTC().Format(time.RFC3339Nano)}
                var name string
                var remaining int64
                unlimited := false
                var deadline string
                switch sess.PrincipalKind {
                case "voucher":
                        if v, err := s.Engine.Store.VoucherByID(sess.PrincipalID); err == nil {
                                name = v.Label
                                if v.LimitBytes != nil && *v.LimitBytes > 0 {
                                        remaining = *v.LimitBytes - v.LocalConsumed - v.OtherConsumed
                                } else {
                                        unlimited = true
                                }
                                if v.ExpiresAt != nil {
                                        deadline = time.Unix(*v.ExpiresAt, 0).UTC().Format(time.RFC3339)
                                }
                        }
                case "customer":
                        if c, err := s.Engine.Store.CustomerByID(sess.PrincipalID); err == nil {
                                if c.DisplayName != nil {
                                        name = *c.DisplayName
                                } else {
                                        name = c.Username
                                }
                                if grants, rem, earliest := s.Engine.ActiveGrantsView(c.ID, now); true {
                                        if engine.GrantsHaveUnlimited(grants) {
                                                unlimited = true
                                        } else {
                                                remaining = rem
                                        }
                                        if !earliest.IsZero() {
                                                deadline = earliest.UTC().Format(time.RFC3339)
                                        }
                                }
                        }
                }
                j.Remaining, j.Unlimited, j.Deadline, j.Name = remaining, unlimited, deadline, name
                out = append(out, j)
        }
        writeJSON(w, http.StatusOK, out)
}

func (s *Server) sessionKick(w http.ResponseWriter, r *http.Request, id string) {
        if err := s.Engine.KickByID(id); err != nil {
                writeJSONError(w, http.StatusNotFound, "session_not_found")
                return
        }
        writeJSON(w, http.StatusOK, map[string]bool{"applied": true, "saved": true})
}

type restrictionJSON struct {
        ID         string  `json:"id"`
        DeviceMAC  *string `json:"device_mac,omitempty"`
        VoucherID  *string `json:"voucher_id,omitempty"`
        CustomerID *string `json:"customer_id,omitempty"`
        Reason     string  `json:"reason"`
        ExpiresAt  *string `json:"expires_at"`
}

func (s *Server) restrictionsList(w http.ResponseWriter, r *http.Request) {
        restrs, err := s.Engine.Store.ListRestrictions(s.Engine.Now())
        if err != nil {
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        out := []restrictionJSON{}
        for _, rr := range restrs {
                j := restrictionJSON{ID: rr.ID, DeviceMAC: rr.DeviceMAC, VoucherID: rr.VoucherID,
                        CustomerID: rr.CustomerID, Reason: rr.Reason}
                if rr.ExpiresAt != nil {
                        t := time.Unix(*rr.ExpiresAt, 0).UTC().Format(time.RFC3339)
                        j.ExpiresAt = &t
                }
                out = append(out, j)
        }
        writeJSON(w, http.StatusOK, out)
}

func (s *Server) restrictionsAdd(w http.ResponseWriter, r *http.Request) {
        var body struct {
                TargetKind string `json:"target_kind"`
                Target     string `json:"target"`
                Reason     string `json:"reason"`
                Minutes    int    `json:"minutes"`
        }
        if err := decodeBody(r, &body); err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        if body.Reason == "" {
                body.Reason = "banned"
        }
        var voucherID, customerID, mac string
        switch body.TargetKind {
        case "mac":
                mac = strings.ToLower(strings.TrimSpace(body.Target))
                if !validMAC(mac) {
                        writeJSONError(w, http.StatusBadRequest, "invalid_mac")
                        return
                }
        default:
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        id, err := s.Engine.Store.AddRestriction(voucherID, customerID, mac, body.Reason, body.Minutes, s.Engine.Now())
        if err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        s.Engine.Recheck()
        writeJSON(w, http.StatusOK, map[string]any{"applied": true, "result": map[string]string{"id": id}, "saved": true})
}

func validMAC(mac string) bool {
        parts := strings.Split(mac, ":")
        if len(parts) != 6 {
                return false
        }
        for _, p := range parts {
                if len(p) != 2 {
                        return false
                }
                for _, c := range p {
                        if !strings.ContainsRune("0123456789abcdef", c) {
                                return false
                        }
                }
        }
        return true
}

func (s *Server) restrictionsDelete(w http.ResponseWriter, r *http.Request, id string) {
        if err := s.Engine.Store.DeleteRestriction(id); err != nil {
                writeJSONError(w, http.StatusNotFound, "not_found")
                return
        }
        s.Engine.Recheck()
        writeJSON(w, http.StatusOK, map[string]bool{"applied": true, "saved": true})
}
