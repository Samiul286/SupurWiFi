package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"bago/internal/engine"
	"bago/internal/store"
	"bago/internal/updater"
	"bago/internal/vcode"
	"golang.org/x/crypto/bcrypt"
)

// --- host helpers --------------------------------------------------------

func memInfo(dataDir string) (total, avail, dataFreeMB int64) {
	raw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0, 0
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			fmt.Sscanf(fields[1], "%d", &total)
			total /= 1024
		case "MemAvailable:":
			fmt.Sscanf(fields[1], "%d", &avail)
			avail /= 1024
		}
	}
	dataFreeMB = freeMBAt(dataDir)
	return
}

func loadAvg() float64 {
	raw, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(raw))
	var v float64
	if len(fields) > 0 {
		fmt.Sscanf(fields[0], "%f", &v)
	}
	return v
}

func heapMB() float64 {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return float64(ms.Alloc) / 1024 / 1024
}

func bcryptHash(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(b), err
}

// --- voucher CLI ---------------------------------------------------------

func (s *Server) voucherShow(st *store.Store, e *engine.Engine, code string) Response {
	normalized := vcode.Normalize(code)
	hmacKey, err := st.Secret("voucher_hmac_key", 32)
	if err != nil {
		return fail(err)
	}
	v, err := st.LookupVoucher(vcode.Digest(hmacKey, normalized))
	if err != nil {
		return fail(errMsg("voucher " + normalized + " not found"))
	}
	state := store.VoucherState(v, time.Now())
	statusLine := fmt.Sprintf("%s (status: %s)", strings.ToUpper(state), v.Status)
	var usage string
	if v.LimitBytes != nil && *v.LimitBytes > 0 {
		usage = fmt.Sprintf("%s / %s", humanBytesUnit(float64(v.LocalConsumed+v.OtherConsumed)), humanBytesUnit(float64(*v.LimitBytes)))
	} else {
		usage = humanBytesUnit(float64(v.LocalConsumed+v.OtherConsumed)) + " / unlimited"
	}
	bound := "Not linked"
	if v.BoundMAC != nil {
		bound = *v.BoundMAC
	}
	return ok(fmt.Sprintf("ID:        %s\nState:     %s\nLabel:     %s\nUsage:     %s\nBound MAC: %s\nValid:     %s\n",
		v.ID, statusLine, v.Label, usage, bound, time.Unix(v.ValidUntil, 0).UTC().Format("2006-01-02")))
}

func humanBytesUnit(v float64) string {
	if v >= 1024*1024*1024 {
		return fmt.Sprintf("%.2f GiB", v/1024/1024/1024)
	}
	if v >= 1024*1024 {
		return fmt.Sprintf("%.2f MiB", v/1024/1024)
	}
	if v >= 1024 {
		return fmt.Sprintf("%.2f KiB", v/1024)
	}
	return fmt.Sprintf("%d B", int64(v))
}

func (s *Server) voucherAction(st *store.Store, e *engine.Engine, command, code string) Response {
	normalized := vcode.Normalize(code)
	hmacKey, _ := st.Secret("voucher_hmac_key", 32)
	v, err := st.LookupVoucher(vcode.Digest(hmacKey, normalized))
	if err != nil {
		return fail(errMsg("voucher " + normalized + " not found"))
	}
	switch command {
	case "voucher.pause":
		if err := st.SetVoucherStatus(v.ID, "paused"); err != nil {
			return fail(err)
		}
		e.Recheck()
		return ok("voucher " + normalized + " -> paused")
	case "voucher.resume":
		if err := st.SetVoucherStatus(v.ID, "ready"); err != nil {
			return fail(err)
		}
		e.Recheck()
		return ok("voucher " + normalized + " -> ready")
	case "voucher.revoke":
		if err := st.SetVoucherStatus(v.ID, "revoked"); err != nil {
			return fail(err)
		}
		e.Recheck()
		return ok("voucher " + normalized + " -> revoked")
	case "voucher.reset-device":
		if err := st.ResetVoucherDevice(v.ID); err != nil {
			return fail(errMsg("voucher not bound to any device"))
		}
		e.Log.Printf("voucher %s device binding cleared", v.ID)
		e.Recheck()
		return ok("voucher " + normalized + " -> unbound")
	}
	return fail(errMsg("unknown action"))
}

// --- restrictions CLI ----------------------------------------------------

func (s *Server) restrictionsList(st *store.Store, now time.Time) Response {
	restrs, err := st.ListRestrictions(now)
	if err != nil {
		return fail(err)
	}
	if len(restrs) == 0 {
		return ok("no active restrictions")
	}
	var b strings.Builder
	for _, r := range restrs {
		until := "permanent"
		if r.ExpiresAt != nil {
			until = time.Unix(*r.ExpiresAt, 0).UTC().Format(time.RFC3339)
		}
		target := ""
		if r.DeviceMAC != nil {
			target = *r.DeviceMAC
		}
		if r.CustomerID != nil {
			target = "customer " + *r.CustomerID
		}
		fmt.Fprintf(&b, "%s  %-20s %-12s %s\n", r.ID, target, r.Reason, until)
	}
	return ok(b.String())
}

func (s *Server) restrictionsAdd(st *store.Store, e *engine.Engine, req Request) Response {
	var mac, reason string
	hours := 0
	args := req.Args
	if len(args) < 1 {
		return fail(errUsage("sw restrictions add <mac> [--reason \"…\"] [--hours N]"))
	}
	mac = strings.ToLower(args[0])
	for i := 1; i < len(args); i++ {
		switch {
		case args[i] == "--reason" && i+1 < len(args):
			reason = args[i+1]
			i++
		case args[i] == "--hours" && i+1 < len(args):
			fmt.Sscanf(args[i+1], "%d", &hours)
			i++
		}
	}
	if reason == "" {
		reason = "banned"
	}
	minutes := hours * 60
	id, err := st.AddRestriction("", "", mac, reason, minutes, e.Now())
	if err != nil {
		return fail(err)
	}
	e.Recheck()
	return ok("restriction " + id + " added")
}

func (s *Server) restrictionsRM(st *store.Store, e *engine.Engine, target string) Response {
	// by id, or by MAC
	restrs, _ := st.ListRestrictions(e.Now())
	for _, r := range restrs {
		if r.ID == target || (r.DeviceMAC != nil && *r.DeviceMAC == strings.ToLower(target)) {
			if err := st.DeleteRestriction(r.ID); err != nil {
				return fail(err)
			}
			e.Recheck()
			return ok("restriction " + r.ID + " removed")
		}
	}
	return fail(errMsg("restriction not found"))
}

// --- family / admins ------------------------------------------------------

func (s *Server) familySet(e *engine.Engine, enabled bool, provider string) Response {
	ent := e.Entity()
	ent.Settings.Family = store.FamilySettings{Enabled: enabled, Provider: provider}
	if err := e.Store.SaveSettings(ent.Settings); err != nil {
		return fail(err)
	}
	e.ReloadEntity()
	_ = e.Plat.ApplyFamilyFilter(context.Background(), enabled, provider)
	state := "off"
	if enabled {
		state = "on (" + provider + ")"
	}
	return ok("family filter: " + state)
}

func (s *Server) adminCommand(st *store.Store, req Request) Response {
	switch req.Command {
	case "admins.list":
		admins, err := st.ListAdmins()
		if err != nil {
			return fail(err)
		}
		var b strings.Builder
		for _, a := range admins {
			state := "active"
			if !a.Active {
				state = "disabled"
			}
			fmt.Fprintf(&b, "%-20s %-10s %s\n", a.Username, a.Role, state)
		}
		return ok(b.String())
	case "admins.enable", "admins.disable":
		if len(req.Args) < 1 {
			return fail(errUsage("sw admins enable|disable <username>"))
		}
		a, err := st.AdminByUsername(req.Args[0])
		if err != nil {
			return fail(errMsg("admin not found"))
		}
		active := req.Command == "admins.enable"
		if err := st.SetAdminActive(a.ID, active); err != nil {
			return fail(err)
		}
		return ok("admin " + a.Username + " " + map[bool]string{true: "enabled", false: "disabled"}[active])
	}
	return fail(errMsg("unknown command"))
}

// --- update (GitHub releases) --------------------------------------------

const defaultRepo = "saeed-morshidy/superwifi-hotspot"

type githubRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

func (s *Server) update(req Request) Response {
	if req.Command == "update.check" {
		rel, err := fetchRelease("")
		if err != nil {
			return fail(errMsg("update check: " + err.Error()))
		}
		return ok(fmt.Sprintf("current: %s\nlatest:   %s\n%s", versionString, rel.TagName, updateURL()))
	}
	if req.Command == "update.apply" {
		tag := ""
		if len(req.Args) > 0 {
			tag = strings.TrimSpace(req.Args[0])
		}
		stagingDir := os.TempDir()
		if err := updater.CheckFreeSpace(stagingDir); err != nil {
			return fail(errMsg("update apply: " + err.Error()))
		}
		arch, err := updater.ArchName(runtime.GOARCH)
		if err != nil {
			return fail(errMsg("update apply: " + err.Error()))
		}
		rel, err := fetchRelease(tag)
		if err != nil {
			return fail(errMsg("update apply: " + err.Error()))
		}
		wantAsset := "superwifi-linux-" + arch + ".tar.gz"
		var archiveURL, sumsURL string
		for _, a := range rel.Assets {
			switch a.Name {
			case wantAsset:
				archiveURL = a.BrowserDownloadURL
			case "SHA256SUMS":
				sumsURL = a.BrowserDownloadURL
			}
		}
		if archiveURL == "" || sumsURL == "" {
			return fail(errMsg("update apply: release missing " + wantAsset + " or SHA256SUMS"))
		}
		work, err := os.MkdirTemp(stagingDir, "sw-dl-*")
		if err != nil {
			return fail(errMsg("update apply: " + err.Error()))
		}
		defer os.RemoveAll(work)
		archivePath := filepath.Join(work, wantAsset)
		sumsPath := filepath.Join(work, "SHA256SUMS")
		if err := downloadFile(archiveURL, archivePath); err != nil {
			return fail(errMsg("update apply: download archive: " + err.Error()))
		}
		if err := downloadFile(sumsURL, sumsPath); err != nil {
			return fail(errMsg("update apply: download SHA256SUMS: " + err.Error()))
		}
		if err := updater.VerifySHA256Sums(archivePath, sumsPath); err != nil {
			return fail(errMsg("update apply: " + err.Error()))
		}
		symlinked, err := updater.StageAndInstall(archivePath, stagingDir, "/usr/sbin")
		if err != nil {
			return fail(errMsg("update apply: " + err.Error()))
		}
		mode := "regular binary"
		if symlinked {
			mode = "symlink sw -> superwifid"
		}
		return ok(fmt.Sprintf("installed %s (%s)\nrestart superwifi to activate", rel.TagName, mode))
	}
	return fail(errMsg("unknown update command"))
}

func updateRepo() string {
	if repo := os.Getenv("SW_REPO"); repo != "" {
		return repo
	}
	return defaultRepo
}

func updateURL() string {
	return "https://github.com/" + updateRepo() + "/releases/latest"
}

func fetchRelease(tag string) (*githubRelease, error) {
	url := "https://api.github.com/repos/" + updateRepo() + "/releases/latest"
	if tag != "" {
		url = "https://api.github.com/repos/" + updateRepo() + "/releases/tags/" + tag
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("github: " + resp.Status)
	}
	var rel githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, err
	}
	return &rel, nil
}

func downloadFile(url, dst string) error {
	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("http %s", resp.Status)
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, resp.Body); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

var _ = io.Discard
var _ = engine.KnownResult{}
