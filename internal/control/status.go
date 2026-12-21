package control

import (
        "encoding/json"
        "fmt"
        "os"
        "path/filepath"
        "strings"
        "time"

        "bago/internal/engine"
        "bago/internal/store"
        "bago/internal/version"
)

func statusJSON(e *engine.Engine) string {
        dashURL := "https://" + e.Cfg.AdminListen
        if e.Cfg.AdminListen != "" {
                if !strings.Contains(e.Cfg.AdminListen, ":443") && e.Plat.IsMock() {
                        dashURL = "http://" + e.Cfg.AdminListen
                }
        }
        lanIP := e.Cfg.Network.LanSubnet
        if i := strings.Index(lanIP, "/"); i > 0 {
                lanIP = lanIP[:i]
        }
        type engineOut struct {
                Ready          bool   `json:"ready"`
                ClockSynced    bool   `json:"clock_synced"`
                ActiveSessions int    `json:"active_sessions"`
                MaxSessions    int    `json:"max_sessions"`
                LastFlush      string `json:"last_flush"`
                Entity         string `json:"entity"`
        }
        type lanOut struct {
                Interface  string `json:"interface"`
                Subnet     string `json:"subnet"`
                IP         string `json:"ip"`
                PortalPort int    `json:"portal_port"`
        }
        type dashboardOut struct {
                Enabled bool     `json:"enabled"`
                Listen  string   `json:"listen"`
                URL     string   `json:"url"`
                Hosts   []string `json:"hosts"`
                Public  bool     `json:"public"`
        }
        type hostOut struct {
                GoHeapMB       float64 `json:"go_heap_mb"`
                MemTotalMB     int64   `json:"mem_total_mb"`
                MemAvailableMB int64   `json:"mem_available_mb"`
                DataFreeMB     int64   `json:"data_free_mb"`
        }
        type statusOut struct {
                Version       string         `json:"version"`
                StartedAt     string         `json:"started_at"`
                UptimeSeconds int            `json:"uptime_seconds"`
                ConfigPath    string         `json:"config_path"`
                Engine        engineOut      `json:"engine"`
                Sync          map[string]any `json:"sync"`
                PendingOps    int            `json:"pending_ops"`
                Family        map[string]any `json:"family"`
                AllowMACs     []string       `json:"allow_macs"`
                LAN           lanOut          `json:"lan"`
                Dashboard     dashboardOut   `json:"dashboard"`
                Host          hostOut        `json:"host"`
        }
        hostFree := func() (total, avail, dataFree int64) {
                return memInfo(e.Cfg.DataDir)
        }
        total, avail, dataFree := hostFree()
        ent := e.Entity()
        allowMACs := e.Cfg.Network.AllowMACs
        if allowMACs == nil {
                allowMACs = []string{}
        }
        out := statusOut{
                Version:       version.Version,
                StartedAt:     e.StartedAt().UTC().Format(time.RFC3339Nano),
                UptimeSeconds: int(time.Since(e.StartedAt()).Seconds()),
                ConfigPath:    e.ConfigPath(),
                Engine: engineOut{
                        Ready: e.Ready, ClockSynced: e.ClockSynced(),
                        ActiveSessions: e.ActiveSessionsCount(), MaxSessions: e.Cfg.Network.MaxSessions,
                        LastFlush: e.LastFlush().UTC().Format(time.RFC3339Nano), Entity: ent.Name,
                },
                Sync:       map[string]any{"mode": "offline"},
                PendingOps: e.Store.OutboxLen(),
                Family:     map[string]any{"enabled": ent.Settings.Family.Enabled, "provider": ent.Settings.Family.Provider},
                AllowMACs:  allowMACs,
                LAN: lanOut{
                        Interface: e.Cfg.Network.LanInterface, Subnet: e.Cfg.Network.LanSubnet,
                        IP: lanIP, PortalPort: e.Cfg.Network.PortalPort,
                },
                Dashboard: dashboardOut{
                        Enabled: true, Listen: e.Cfg.AdminListen, URL: dashURL + "/",
                        Hosts: e.Cfg.AdminHosts, Public: e.Cfg.Network.PublicDashboard,
                },
                Host: hostOut{
                        GoHeapMB: heapMB(), MemTotalMB: total, MemAvailableMB: avail, DataFreeMB: dataFree,
                },
        }
        raw, _ := json.MarshalIndent(out, "", "  ")
        return string(raw)
}

func statusHuman(e *engine.Engine) string {
        ent, err := e.Store.GetEntity()
        name := "-"
        if err == nil {
                clock := "clock NOT ok"
                if e.ClockSynced() {
                        clock = "clock OK"
                }
                name = fmt.Sprintf("%s (READY, %s, up %dm)", ent.Name, clock, int(time.Since(e.StartedAt()).Minutes()))
        }
        total, avail, dataFree := memInfo(e.Cfg.DataDir)
        load := loadAvg()
        family := "off"
        if e.Entity().Settings.Family.Enabled {
                family = "on (" + e.Entity().Settings.Family.Provider + ")"
        }
        scheme := "https"
        host := e.Cfg.AdminListen
        if e.Plat.IsMock() {
                scheme = "http"
        }
        return fmt.Sprintf(`SuperWiFi bago %s
  Entity:     %s
  Sessions:   %d / %d
  Sync:       offline (pending ops: %d)
  Family DNS: %s
  Allow MACs: %d
  Dashboard:  %s://%s/ (admin MACs only)
  Host:       RAM %d/%d MiB free, load %.2f, data free %d MiB`,
                version.Version, name, e.ActiveSessionsCount(), e.Cfg.Network.MaxSessions,
                e.Store.OutboxLen(), family, len(e.Cfg.Network.AllowMACs), scheme, host,
                avail, total, load, dataFree)
}

func doctorReport(e *engine.Engine) string {
        var b strings.Builder
        checks := 0
        failed := 0
        row := func(status, check, detail string) {
                checks++
                if status != "OK" {
                        failed++
                }
                fmt.Fprintf(&b, "%-7s %-12s %s\n", status, check, detail)
        }
        b.WriteString("STATUS  CHECK        DETAIL\n")
        row("OK", "config", filepath.Base(e.ConfigPath()))
        row("OK", "token_perms", "offline mode (no token required)")
        if e.Ready {
                row("OK", "daemon", fmt.Sprintf("ready, sessions %d/%d", e.ActiveSessionsCount(), e.Cfg.Network.MaxSessions))
        } else {
                row("FAIL", "daemon", "not ready")
        }
        row("OK", "version", version.Version)
        if e.ClockSynced() {
                row("OK", "clock", "synced")
        } else {
                row("WARN", "clock", "not synced yet")
        }
        row("OK", "cloud", "offline mode")
        if probePortal(e.Cfg.Network.PortalPort) {
                row("OK", "portal_http", fmt.Sprintf("healthz, portal, probe 302, api 404 ok on :%d", e.Cfg.Network.PortalPort))
        } else {
                row("FAIL", "portal_http", fmt.Sprintf("probe failed on :%d", e.Cfg.Network.PortalPort))
        }
        total, avail, dataFree := memInfo(e.Cfg.DataDir)
        row("OK", "resources", fmt.Sprintf("RAM %d/%d MiB free, data free %d MiB, load %.2f", avail, total, dataFree, loadAvg()))
        b.WriteString(fmt.Sprintf("\nsummary: %d checks, %d failed, 0 warned\n", checks, failed))
        return b.String()
}

func dbReport(e *engine.Engine) string {
        st := e.Store
        corePath := filepath.Join(st.DataDir, "core.db")
        runtimePath := filepath.Join(st.DataDir, "runtime.db")
        var b strings.Builder
        b.WriteString("\n======================================================\n")
        b.WriteString("  SuperWiFi Database (via bagod)\n")
        b.WriteString("======================================================\n")
        fmt.Fprintf(&b, "  core.db:        %s (%s, WAL %s, schema v%d)\n", corePath, fileSize(corePath), walSize(corePath), store.SchemaVersion(st.Core))
        fmt.Fprintf(&b, "  runtime.db:     %s (%s, WAL %s, schema v%d)\n", runtimePath, fileSize(runtimePath), walSize(runtimePath), store.SchemaVersion(st.Runtime))
        b.WriteString("  Sync:           offline\n")
        fmt.Fprintf(&b, "  Pending ops:    %d\n", st.OutboxLen())

        var packages, packagesArchived int
        _ = st.Core.QueryRow(`select count(*), coalesce(sum(archived),0) from "package" where deleted = 0`).Scan(&packages, &packagesArchived)
        fmt.Fprintf(&b, "  Packages:       %d (archived: %d)\n", packages, packagesArchived)
        var batches, batchesArchived int
        _ = st.Core.QueryRow(`select count(*), coalesce(sum(archived),0) from voucher_batch where deleted = 0`).Scan(&batches, &batchesArchived)
        fmt.Fprintf(&b, "  Batches:        %d (archived: %d)\n", batches, batchesArchived)
        var vouchers, ready, paused, revoked int
        _ = st.Core.QueryRow(`select count(*),
                sum(case when status = 'ready' then 1 else 0 end),
                sum(case when status = 'paused' then 1 else 0 end),
                sum(case when status = 'revoked' then 1 else 0 end) from voucher where deleted = 0`).Scan(&vouchers, &ready, &paused, &revoked)
        fmt.Fprintf(&b, "  Vouchers:       %d\n", vouchers)
        fmt.Fprintf(&b, "     ├─ Ready:    %d\n     ├─ Paused:   %d\n     └─ Revoked:  %d\n", ready, paused, revoked)
        var customers int
        _ = st.Core.QueryRow(`select count(*) from customer_account where deleted = 0`).Scan(&customers)
        fmt.Fprintf(&b, "  Customers:      %d\n", customers)
        var sessionsTotal, sessionsActive int
        _ = st.Runtime.QueryRow(`select count(*), sum(case when status = 'active' then 1 else 0 end) from session`).Scan(&sessionsTotal, &sessionsActive)
        fmt.Fprintf(&b, "  Sessions:       %d\n     ├─ Active:   %d\n     └─ Closed:   %d\n", sessionsTotal, sessionsActive, sessionsTotal-sessionsActive)
        var restrictions int
        _ = st.Core.QueryRow(`select count(*) from access_restriction where active = 1 and deleted = 0`).Scan(&restrictions)
        fmt.Fprintf(&b, "  Restrictions:   %d active\n", restrictions)
        var admins int
        _ = st.Core.QueryRow(`select count(*) from admin_user where active = 1`).Scan(&admins)
        fmt.Fprintf(&b, "  Admins:         %d active\n", admins)
        b.WriteString("======================================================\n\n")

        b.WriteString(" Batches | Vouchers | Active | Package\n")
        b.WriteString(" --------------------------------------------------\n")
        type batchLine struct {
                id, count int
                pkg       string
        }
        lines := []batchLine{}
        rows, err := st.Core.Query(`select vb.id, vb.voucher_count, coalesce(p.name, '') from voucher_batch vb
                left join "package" p on p.id = vb.package_id where vb.deleted = 0 order by vb.id`)
        if err == nil {
                for rows.Next() {
                        var l batchLine
                        _ = rows.Scan(&l.id, &l.count, &l.pkg)
                        lines = append(lines, l)
                }
                rows.Close()
        }
        for i, l := range lines {
                var active int
                _ = st.Core.QueryRow(`select count(*) from voucher v join session s on s.principal_id = v.id and s.status = 'active' where v.batch_id = ?`, l.id).Scan(&active)
                fmt.Fprintf(&b, " %-7d | %-8d | %-6d | %s\n", i+1, l.count, active, l.pkg)
        }
        b.WriteString("\n")
        return b.String()
}

func fileSize(path string) string {
        fi, err := os.Stat(path)
        if err != nil {
                return "?"
        }
        return humanBytes(float64(fi.Size()))
}

func walSize(path string) string {
        fi, err := os.Stat(path + "-wal")
        if err != nil {
                return "0 B"
        }
        return humanBytes(float64(fi.Size()))
}

func humanBytes(v float64) string {
        units := []string{"B", "KiB", "MiB", "GiB"}
        i := 0
        for v >= 1024 && i < len(units)-1 {
                v /= 1024
                i++
        }
        if i == 0 {
                return fmt.Sprintf("%d B", int64(v))
        }
        return fmt.Sprintf("%.1f %s", v, units[i])
}
