// Package config loads and saves /etc/bago/node.json.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Network is the network block of node.json.
type Network struct {
	LanInterface     string   `json:"lan_interface"`
	LanSubnet        string   `json:"lan_subnet"`
	ManageRootQdisc  bool     `json:"manage_root_qdisc"`
	GateTTLSeconds   int      `json:"gate_ttl_seconds"`
	PortalPort       int      `json:"portal_port"`
	MaxSessions      int      `json:"max_sessions"`
	AdminMACs        []string `json:"admin_macs"`
	AllowMACs        []string `json:"allow_macs,omitempty"`
	PublicDashboard  bool     `json:"public_dashboard,omitempty"`
	AdminIP          string   `json:"admin_ip,omitempty"`
}

// Cloud is the optional cloud (FAS) block.
type Cloud struct {
	FasURL    string `json:"fas_url,omitempty"`
	NodeToken string `json:"node_token,omitempty"`
}

// NodeConfig is the whole node.json document.
type NodeConfig struct {
	Platform       string   `json:"platform"`
	DataDir        string   `json:"data_dir"`
	PortalDir      string   `json:"portal_dir"`
	Listen         string   `json:"listen"`
	ControlSocket  string   `json:"control_socket"`
	NTPMarker      string   `json:"ntp_marker"`
	AdminListen    string   `json:"admin_listen"`
	AdminHosts     []string `json:"admin_hosts"`
	AdminTLS       bool     `json:"admin_tls"`
	FlushSeconds   int      `json:"flush_seconds,omitempty"`
	Network        Network  `json:"network"`
	Cloud          Cloud    `json:"cloud,omitempty"`
}

// Default returns the stock OpenWrt node configuration.
func Default() *NodeConfig {
	return &NodeConfig{
		Platform:      "openwrt",
		DataDir:       "/etc/bago/data",
		PortalDir:     "/usr/share/bago/portal",
		Listen:        ":8080",
		ControlSocket: "/var/run/bago/control.sock",
		NTPMarker:     "/var/run/bago/ntp-synced",
		AdminListen:   "10.0.0.2:443",
		AdminHosts:    []string{"10.0.0.2", "admin.superwifi.lan"},
		AdminTLS:      true,
		Network: Network{
			LanInterface:    "br-lan",
			LanSubnet:       "192.168.1.1/24",
			ManageRootQdisc: true,
			GateTTLSeconds:  20,
			PortalPort:      8080,
			MaxSessions:     100,
		},
	}
}

// Load reads node.json from path, applying defaults for missing fields.
func Load(path string) (*NodeConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg := Default()
	if err := json.Unmarshal(raw, cfg); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	cfg.normalize()
	return cfg, nil
}

func (c *NodeConfig) normalize() {
	if c.FlushSeconds <= 0 {
		c.FlushSeconds = 60
	}
	if c.Network.GateTTLSeconds <= 0 {
		c.Network.GateTTLSeconds = 20
	}
	if c.Network.MaxSessions <= 0 {
		c.Network.MaxSessions = 100
	}
	if c.Network.PortalPort == 0 {
		c.Network.PortalPort = 8080
	}
	if c.Platform == "" {
		c.Platform = "openwrt"
	}
}

// Validate enforces the documented invariants.
func (c *NodeConfig) Validate() error {
	if c.Platform != "openwrt" && c.Platform != "mock" {
		return fmt.Errorf("unknown platform %q (openwrt, mock)", c.Platform)
	}
	if !c.AdminTLS && c.Platform != "mock" {
		return fmt.Errorf("admin_tls=false is only allowed on the mock platform")
	}
	if c.Cloud.FasURL != "" && !strings.HasPrefix(c.Cloud.FasURL, "https://") {
		return fmt.Errorf("cloud.fas_url must be https")
	}
	if c.Network.PublicDashboard && c.Network.AdminIP == "" {
		return fmt.Errorf("public_dashboard requires admin_ip")
	}
	return nil
}

// Save writes the config atomically with 0600 permissions.
func (c *NodeConfig) Save(path string) error {
	if dir := filepath.Dir(path); dir != "." {
		_ = os.MkdirAll(dir, 0o700)
	}
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// AllowList returns the portal/shaping bypass MAC list.
func (c *NodeConfig) AllowList() []string { return c.Network.AllowMACs }

// AllowAdd appends a MAC to network.allow_macs (atomically, then the caller restarts).
func (c *NodeConfig) AllowAdd(path, mac string) error {
	mac = strings.ToLower(strings.TrimSpace(mac))
	for _, m := range c.Network.AllowMACs {
		if m == mac {
			return nil
		}
	}
	c.Network.AllowMACs = append(c.Network.AllowMACs, mac)
	return c.Save(path)
}

// AllowRM removes a MAC from network.allow_macs.
func (c *NodeConfig) AllowRM(path, mac string) error {
	mac = strings.ToLower(strings.TrimSpace(mac))
	out := c.Network.AllowMACs[:0]
	for _, m := range c.Network.AllowMACs {
		if m != mac {
			out = append(out, m)
		}
	}
	c.Network.AllowMACs = out
	return c.Save(path)
}

// AdminMACAdd appends a MAC to network.admin_macs and saves atomically.
func (c *NodeConfig) AdminMACAdd(path, mac string) error {
	mac = strings.ToLower(strings.TrimSpace(mac))
	for _, m := range c.Network.AdminMACs {
		if strings.ToLower(strings.TrimSpace(m)) == mac {
			return nil
		}
	}
	c.Network.AdminMACs = append(c.Network.AdminMACs, mac)
	return c.Save(path)
}

// AdminMACRM removes a MAC from network.admin_macs and saves atomically.
func (c *NodeConfig) AdminMACRM(path, mac string) error {
	mac = strings.ToLower(strings.TrimSpace(mac))
	out := make([]string, 0, len(c.Network.AdminMACs))
	for _, m := range c.Network.AdminMACs {
		if strings.ToLower(strings.TrimSpace(m)) != mac {
			out = append(out, m)
		}
	}
	c.Network.AdminMACs = out
	return c.Save(path)
}
