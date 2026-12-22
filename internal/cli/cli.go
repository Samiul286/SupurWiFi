// Package cli is the sw command-line client: it talks to the daemon over
// the control socket. The same binary acts as superwifid or sw depending
// on argv[0].
package cli

import (
        "encoding/json"
        "flag"
        "fmt"
        "io"
        "net"
        "os"
        "strings"

        "bago/internal/control"
        "bago/internal/version"
)

// Main runs the sw CLI; it returns the process exit code.
func Main(argv []string) int {
        fs := flag.NewFlagSet("sw", flag.ContinueOnError)
        fs.SetOutput(io.Discard)
        jsonOut := fs.Bool("json", false, "structured output")
        socket := fs.String("socket", "/var/run/bago/control.sock", "control socket path")
        cfgPath := fs.String("config", "/etc/bago/node.json", "node config")
        showVersion := fs.Bool("version", false, "print version")
        _ = fs.Parse(argv)

        if *showVersion {
                fmt.Printf("sw:         %s\nsuperwifid: %s\nplatform:   %s\nopenwrt:    -\n",
                        version.Version, version.Version, platformString())
                return 0
        }
        args := fs.Args()
        if len(args) == 0 {
                usage()
                return 2
        }
        jsonFlag = *jsonOut

        // resolve the socket path from the config when --socket was not given
        if *socket == "" || !flagPassed(fs, "socket") {
                if path := socketFromConfig(*cfgPath); path != "" {
                        *socket = path
                }
        }

        // stdin-carrying commands read the password from the terminal
        stdinData := ""
        switch args[0] {
        case "admins":
                if len(args) >= 2 && (args[1] == "set" || args[1] == "add") {
                        stdinData = readStdin()
                }
        case "admin-add":
                stdinData = readStdin()
        }

        command, payload := commandFor(args)
        if command == "" {
                usage()
                return 2
        }
        conn, err := net.Dial("unix", *socket)
        if err != nil {
                fmt.Fprintf(os.Stderr, "error: cannot reach the daemon on %s: %v\n", *socket, err)
                return 1
        }
        defer conn.Close()
        _ = json.NewEncoder(conn).Encode(control.Request{Command: command, Args: payload, Stdin: stdinData})
        var resp control.Response
        if err := json.NewDecoder(conn).Decode(&resp); err != nil {
                fmt.Fprintf(os.Stderr, "error: bad daemon response: %v\n", err)
                return 1
        }
        if *jsonOut && command == "status" {
                fmt.Println(resp.Output)
                return exitOf(resp)
        }
        if !resp.OK {
                fmt.Fprintf(os.Stderr, "error: %s\n", resp.Error)
                return 1
        }
        if strings.HasSuffix(resp.Output, "\n") {
                fmt.Print(resp.Output)
        } else {
                fmt.Println(resp.Output)
        }
        return exitOf(resp)
}

func exitOf(resp control.Response) int {
        if !resp.OK {
                return 1
        }
        if strings.Contains(resp.Error, "failed") {
                return 1
        }
        return 0
}

func flagPassed(fs *flag.FlagSet, name string) bool {
        passed := false
        fs.Visit(func(f *flag.Flag) {
                if f.Name == name {
                        passed = true
                }
        })
        return passed
}

func socketFromConfig(cfgPath string) string {
        raw, err := os.ReadFile(cfgPath)
        if err != nil {
                return ""
        }
        var cfg struct {
                ControlSocket string `json:"control_socket"`
        }
        if json.Unmarshal(raw, &cfg) != nil {
                return ""
        }
        return cfg.ControlSocket
}

func readStdin() string {
        raw := make([]byte, 0, 128)
        buf := make([]byte, 128)
        for {
                n, err := os.Stdin.Read(buf)
                raw = append(raw, buf[:n]...)
                if err != nil || n == 0 {
                        break
                }
        }
        return string(raw)
}

// commandFor maps argv to a control command + args.
var jsonFlag = false

func commandFor(args []string) (string, []string) {
        head := args[0]
        rest := args[1:]
        switch head {
        case "status":
                if (len(rest) > 0 && rest[0] == "--json") || jsonFlag {
                        return "status.json", nil
                }
                return "status", nil
        case "r", "reload":
                return "reload", nil
        case "restart":
                return "restart", nil
        case "init":
                return "init", rest
        case "db":
                return "db", nil
        case "doctor":
                return "doctor", nil
        case "logs":
                n := "40"
                if len(rest) > 0 {
                        n = rest[0]
                }
                return "logs", []string{n}
        case "flush":
                return "flush", nil
        case "sync":
                return "sync", nil
        case "version":
                return "version", nil
        case "update":
                sub := "check"
                if len(rest) > 0 {
                        sub = rest[0]
                }
                return "update." + sub, rest[1:]
        case "sessions":
                if len(rest) == 0 || rest[0] == "list" {
                        return "sessions.list", nil
                }
                if rest[0] == "kick" {
                        return "sessions.kick", rest[1:]
                }
        case "admins":
                if len(rest) == 0 {
                        return "admins.list", nil
                }
                switch rest[0] {
                case "list":
                        return "admins.list", nil
                case "set":
                        return "admins.set", rest[1:]
                case "enable", "disable":
                        return "admins." + rest[0], rest[1:]
                case "add": // installer-era alias of `admins set`
                        return "admins.set", rest[1:]
                }
        case "admin-add": // shipped installer spelling
                return "admins.set", rest
        case "allow":
                if len(rest) == 0 || rest[0] == "list" {
                        return "allow.list", nil
                }
                return "allow."+rest[0], rest[1:]
        case "voucher":
                if len(rest) < 1 {
                        return "", nil
                }
                switch rest[0] {
                case "show", "pause", "resume", "revoke", "reset-device":
                        return "voucher." + rest[0], rest[1:]
                }
        case "restrictions":
                if len(rest) == 0 || rest[0] == "list" {
                        return "restrictions.list", nil
                }
                if rest[0] == "rm" {
                        return "restrictions.rm", rest[1:]
                }
                if rest[0] == "add" {
                        return "restrictions.add", rest[1:]
                }
        case "family":
                if len(rest) == 0 || rest[0] == "status" {
                        return "family.status", nil
                }
                return "family." + rest[0], rest[1:]
        }
        return "", nil
}

func platformString() string {
        return fmt.Sprintf("%s/%s", osName(), arch())
}

func osName() string { return "linux" }

func arch() string {
        switch {
        case strings.Contains(goArch(), "arm64") || goArch() == "arm64":
                return "arm64"
        case strings.Contains(goArch(), "386"):
                return "x86"
        }
        return map[string]string{
                "amd64": "amd64", "arm": "armv7", "arm64": "arm64", "386": "386",
        }[goArch()]
}

func goArch() string { return runtimeGOARCH }

func usage() {
        fmt.Fprint(os.Stderr, `Usage: sw <command> [args]

Commands:
  status [--json]          summary (version, entity, sessions, sync, host)
  init "<name>" [tz] [cur] create the offline entity
  db                       database report
  doctor                   8 read-only checks
  logs [N]                 last N log lines
  reload | r                re-check devices + rebuild kernel state
  restart                  clean stop/start
  sync                     immediate cloud sync
  flush                    flush RAM counters to SQLite
  update [check|apply]     release check / staged apply
  version                  binary versions
  sessions [list|kick <id|mac>]
  restrictions [list|add <mac> --reason "…" --hours N|rm <id|mac>]
  allow [list|add|rm <mac>]
  family [status|on [provider]|off]
  admins [list|set <user> [role]|enable|disable <user>]
  voucher show|revoke|pause|resume|reset-device <code>
`)
}
