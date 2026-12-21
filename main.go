// Command superwifid is the SuperWiFi daemon; via the sw symlink the same
// binary acts as the CLI (dispatched on argv[0]).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"bago/internal/admin"
	"bago/internal/cli"
	"bago/internal/config"
	"bago/internal/control"
	"bago/internal/engine"
	"bago/internal/kernel"
	"bago/internal/portal"
	"bago/internal/store"
	"bago/internal/tlsca"
	"bago/internal/version"
)

func main() {
	if strings.HasSuffix(os.Args[0], "sw") || filepath.Base(os.Args[0]) == "sw" {
		os.Exit(cli.Main(os.Args[1:]))
	}
	fs := flag.NewFlagSet("superwifid", flag.ExitOnError)
	cfgPath := fs.String("config", "/etc/bago/node.json", "local configuration")
	showVersion := fs.Bool("version", false, "print version")
	fs.Parse(os.Args[1:])
	if *showVersion {
		fmt.Println(version.Version)
		return
	}
	if err := run(*cfgPath); err != nil {
		log.Fatalf("fatal: %v", err)
	}
}

func run(cfgPath string) error {
	log.SetFlags(0)
	log.SetPrefix("")

	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	if err := cfg.Validate(); err != nil {
		return err
	}

	// single-daemon lock
	lockPath := filepath.Join(cfg.DataDir, "bagod.lock")
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return err
	}
	if _, err := os.Stat(lockPath); err == nil {
		if pid, _ := os.ReadFile(lockPath); len(pid) > 0 {
			if processAlive(strings.TrimSpace(string(pid))) {
				return fmt.Errorf("another bagod is running")
			}
		}
	}
	_ = os.WriteFile(lockPath, []byte(fmt.Sprintf("%d", os.Getpid())), 0o600)
	defer os.Remove(lockPath)

	plat := kernel.For(cfg.Platform, cfg.Network.LanInterface, cfg.Network.LanSubnet,
		cfg.Network.AdminMACs, cfg.Network.AllowMACs, cfg.Network.ManageRootQdisc, cfg.Network.PortalPort)

	log.Printf("bago %s, platform profile %s", version.Version, plat.Profile())
	if cfg.Cloud.FasURL == "" {
		log.Printf("no cloud configured: offline-only router")
	} else {
		log.Printf("cloud configured: %s", cfg.Cloud.FasURL)
	}

	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()

	// TLS CA (admin listener) — mock profile serves plain HTTP
	var tlsCert, tlsKey string
	if cfg.AdminTLS {
		cert, key, fingerprint, err := tlsca.Ensure(cfg.DataDir)
		if err != nil {
			return err
		}
		tlsCert, tlsKey = cert, key
		log.Printf("CA SHA-256: %s", fingerprint)
		log.Printf("dashboard https://%s", cfg.AdminListen)
	} else {
		log.Printf("dashboard http://%s (mock lab, no TLS)", cfg.AdminListen)
	}

	eng := engine.New(st, plat, cfg, log.Default())
	eng.SetConfigPath(cfgPath)

	if _, err := st.GetEntity(); err != nil {
		_ = eng.Entity()
	}
	if admins, _ := st.ListAdmins(); len(admins) == 0 {
		log.Printf("no dashboard admin yet: run `sw admins set <username> owner`")
	}

	ctrl := &control.Server{Engine: eng, Socket: cfg.ControlSocket}
	if err := ctrl.Listen(); err != nil {
		return err
	}
	go ctrl.Serve()

	if err := eng.Start(); err != nil {
		return err
	}
	fam := eng.Entity().Settings.Family
	if fam.Enabled {
		log.Printf("family filter on (%s)", fam.Provider)
	}

	portalSrv := portal.NewServer(cfg, eng)
	adminSrv := admin.NewServer(cfg, eng)
	if tlsCert != "" {
		adminSrv.CAPath = filepath.Join(cfg.DataDir, "ca.crt")
	}

	errCh := make(chan error, 2)
	go func() {
		errCh <- portalSrv.ListenAndServe(cfg.Listen)
	}()
	go func() {
		errCh <- adminSrv.ListenAndServe(cfg.AdminListen, tlsCert, tlsKey)
	}()

	log.Printf("bago ready at %s", cfg.Listen)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		log.Printf("signal %s: stopping", sig)
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			log.Printf("listener failed: %v", err)
		}
	}
	eng.Stop()
	ctrl.Close()
	return nil
}

var _ = json.Marshal
var _ = net.JoinHostPort
var _ = runtime.GOOS
var _ = time.Now
