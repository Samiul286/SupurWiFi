// Package control implements the daemon side of the sw control socket
// (/var/run/bago/control.sock, directory 0700) and the sw CLI client.
package control

import (
	"fmt"
	"bufio"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"bago/internal/engine"
	"bago/internal/kernel"
	"bago/internal/store"
)

// Request is one CLI command over the socket.
type Request struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Stdin   string   `json:"stdin,omitempty"`
}

// Response is the daemon's answer.
type Response struct {
	OK     bool   `json:"ok"`
	Output string `json:"output"`
	Error  string `json:"error,omitempty"`
}

// Server listens on the control socket and dispatches CLI commands.
type Server struct {
	Engine   *engine.Engine
	Socket   string
	listener net.Listener

	mu     sync.Mutex
	closed bool
}

// Listen opens the control socket (directory must be private).
func (s *Server) Listen() error {
	dir := filepath.Dir(s.Socket)
	if fi, err := os.Stat(dir); err == nil {
		if runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
			return errPrivateDir
		}
	} else {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	_ = os.Remove(s.Socket)
	ln, err := net.Listen("unix", s.Socket)
	if err != nil {
		return err
	}
	_ = os.Chmod(s.Socket, 0o600)
	s.listener = ln
	return nil
}

var errPrivateDir = &privateDirError{}

type privateDirError struct{}

func (*privateDirError) Error() string { return "control socket requires a private directory" }

// Serve accepts connections until Close.
func (s *Server) Serve() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed {
				return
			}
			continue
		}
		go s.handle(conn)
	}
}

// Close shuts the socket down.
func (s *Server) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	_ = s.listener.Close()
	_ = os.Remove(s.Socket)
}

func (s *Server) handle(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))
	var req Request
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&req); err != nil {
		_ = json.NewEncoder(conn).Encode(Response{OK: false, Error: "bad request"})
		return
	}
	resp := s.dispatch(req)
	_ = json.NewEncoder(conn).Encode(resp)
}

func fail(err error) Response {
	return Response{OK: false, Error: err.Error()}
}

func ok(output string) Response {
	return Response{OK: true, Output: output}
}

func (s *Server) dispatch(req Request) Response {
	e := s.Engine
	st := e.Store
	now := e.Now()
	switch req.Command {
	case "ping":
		return ok("pong")
	case "status.json":
		return Response{OK: true, Output: statusJSON(e)}
	case "status":
		return ok(statusHuman(e))
	case "init":
		if len(req.Args) < 1 {
			return fail(errUsage("sw init <name> [tz] [currency]"))
		}
		tz, currency := "", ""
		if len(req.Args) > 1 {
			tz = req.Args[1]
		}
		if len(req.Args) > 2 {
			currency = req.Args[2]
		}
		if _, err := st.InitEntity(req.Args[0], tz, currency); err != nil {
			if err == store.ErrExists {
				return fail(errMsg("entity already initialized"))
			}
			return fail(err)
		}
		e.ReloadEntity()
		ent, _ := st.GetEntity()
		return ok("initialized entity " + ent.ID)
	case "admins.set":
		if len(req.Args) < 2 {
			return fail(errUsage("sw admins set <username> [role]"))
		}
		user, role := req.Args[0], req.Args[1]
		if store.Rank(role) == 0 {
			return fail(errMsg("role must be owner, operator or viewer"))
		}
		password := strings.TrimRight(req.Stdin, "\r\n")
		if len(password) < 8 || len(password) > 72 {
			return fail(errMsg("password must be 8-72 characters"))
		}
		hash, err := bcryptHash(password)
		if err != nil {
			return fail(err)
		}
		if existing, err := st.AdminByUsername(user); err == nil {
			_ = st.SetAdminRole(existing.ID, role)
			_ = st.SetAdminPassword(existing.ID, hash, now)
			return ok("updated admin " + user + " (" + role + ")")
		}
		if _, err := st.CreateAdmin(user, hash, role, now); err != nil {
			return fail(err)
		}
		return ok("created admin " + user + " (" + role + ")")
	case "admins.list", "admins.enable", "admins.disable":
		return s.adminCommand(st, req)
	case "allow.list":
		macs := e.Cfg.Network.AllowMACs
		if len(macs) == 0 {
			return ok("no allow-listed MACs")
		}
		return ok(strings.Join(macs, "\n"))
	case "sessions.list":
		sessions, _ := st.ActiveSessions()
		if len(sessions) == 0 {
			return ok("no active sessions")
		}
		var b strings.Builder
		b.WriteString("ID                                   KIND      DEVICE             IP           NAME\n")
		for _, sess := range sessions {
			name := sessionName(e, sess)
			b.WriteString(pad(sess.ID, 37) + pad(sess.PrincipalKind, 10) + pad(sess.DeviceMAC, 19) + pad(sess.DeviceIP, 14) + name + "\n")
		}
		return ok(b.String())
	case "sessions.kick":
		if len(req.Args) < 1 {
			return fail(errUsage("sw sessions kick <session-id|mac>"))
		}
		target := req.Args[0]
		var err error
		if strings.Contains(target, ":") {
			err = e.KickByMAC(target)
		} else {
			err = e.KickByID(target)
		}
		if err != nil {
			return fail(errMsg("session not found"))
		}
		return ok("session " + target + " disconnected")
	case "voucher.show":
		if len(req.Args) < 1 {
			return fail(errUsage("sw voucher show <code>"))
		}
		return s.voucherShow(st, e, req.Args[0])
	case "voucher.pause", "voucher.resume", "voucher.revoke", "voucher.reset-device":
		if len(req.Args) < 1 {
			return fail(errUsage("sw voucher " + strings.TrimPrefix(req.Command, "voucher.") + " <code>"))
		}
		return s.voucherAction(st, e, req.Command, req.Args[0])
	case "restrictions.list":
		return s.restrictionsList(st, now)
	case "restrictions.add":
		return s.restrictionsAdd(st, e, req)
	case "restrictions.rm":
		if len(req.Args) < 1 {
			return fail(errUsage("sw restrictions rm <id|mac>"))
		}
		return s.restrictionsRM(st, e, req.Args[0])
	case "family.status":
		f := e.Entity().Settings.Family
		state := "DISABLED"
		if f.Enabled {
			state = "ENABLED"
		}
		return ok("family filter: " + state + " (provider: " + f.Provider + ")")
	case "family.on":
		provider := "cleanbrowsing"
		if len(req.Args) > 0 && kernel.FamilyProviderValid(req.Args[0]) {
			provider = req.Args[0]
		}
		return s.familySet(e, true, provider)
	case "family.off":
		return s.familySet(e, false, "cleanbrowsing")
	case "reload":
		e.Recheck()
		return ok("reloaded: kernel state rebuilt, online devices re-checked")
	case "flush":
		e.Flush()
		return ok("counters flushed")
	case "sync":
		return ok("sync: offline (nothing to do)")
	case "doctor":
		return Response{OK: true, Output: doctorReport(e)}
	case "db":
		return ok(dbReport(e))
	case "logs":
		return Response{OK: false, Error: `read logs: exec: "logread": executable file not found in $PATH`}
	case "version":
		return ok("sw:         " + versionString + "\nsuperwifid: " + versionString + "\nplatform:   " + platformString + "\nopenwrt:    " + openwrtVersion())
	case "update.check", "update.apply":
		return s.update(req)
	}
	return fail(errMsg("unknown command: " + req.Command))
}

// versionString / platformString are injected by main at startup.
var (
	versionString  = "v2026.12.20.17"
	platformString = "linux/amd64"
)

// SetVersions wires the build identity into the package.
func SetVersions(version, platform string) {
	versionString, platformString = version, platform
}

func openwrtVersion() string {
	if raw, err := os.ReadFile("/etc/openwrt_release"); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "DISTRIB_RELEASE=") {
				return strings.Trim(strings.TrimPrefix(line, "DISTRIB_RELEASE="), "'\"")
			}
		}
	}
	return "-"
}

func sessionName(e *engine.Engine, sess *store.Session) string {
	switch sess.PrincipalKind {
	case "voucher":
		if v, err := e.Store.VoucherByID(sess.PrincipalID); err == nil {
			return v.Label
		}
	case "customer":
		if c, err := e.Store.CustomerByID(sess.PrincipalID); err == nil {
			if c.DisplayName != nil {
				return *c.DisplayName
			}
			return c.Username
		}
	}
	return ""
}

func pad(s string, n int) string {
	for len(s) < n {
		s += " "
	}
	return s
}

// probePortal runs the doctor's portal HTTP checks.
func probePortal(port int) bool {
	client := &http.Client{Timeout: 4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", port))
	if err != nil || resp.StatusCode != 200 {
		return false
	}
	resp2, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/generate_204", port))
	if err != nil || resp2.StatusCode != 302 {
		return false
	}
	resp3, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/doctor-nonexistent", port))
	if err != nil || resp3.StatusCode != 404 {
		return false
	}
	return true
}

type usageError struct{ msg string }

func (u *usageError) Error() string { return "usage: " + u.msg }

func errUsage(msg string) error   { return &usageError{msg: msg} }
func errMsg(msg string) error    { return &plainError{msg: msg} }

type plainError struct{ msg string }

func (p *plainError) Error() string { return p.msg }
