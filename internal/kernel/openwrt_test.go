package kernel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNFTRuleset443DropOrdering(t *testing.T) {
	o := &openwrtPlatform{
		lanInterface: "br-lan",
		lanSubnet:    "192.168.1.1/24",
		wanInterface: "pppoe-wan",
		adminMACs:    []string{"aa:bb:cc:dd:ee:01"},
		allowMACs:    []string{"aa:bb:cc:dd:ee:02"},
		portalPort:   8080,
	}
	rules := o.nftRuleset()

	start := strings.Index(rules, "chain forward_guard {")
	if start < 0 {
		t.Fatal("forward_guard chain missing")
	}
	end := strings.Index(rules[start:], "\n }")
	if end < 0 {
		t.Fatal("forward_guard chain closing brace missing")
	}
	chain := rules[start : start+end]

	if strings.Contains(chain, "dport 443 reject") || strings.Contains(chain, "tcp reset") || strings.Contains(chain, "port-unreachable") {
		t.Fatalf("expected silent drop for port 443, got reject rule in:\n%s", chain)
	}

	markers := []string{
		`ether saddr @allow_macs ct mark set ct mark | 0x100 accept`,
		`oifname "pppoe-wan" ct mark & 0x100 == 0x100 accept`,
		`ether saddr . ip saddr @authenticated accept`,
		`iifname "br-lan" meta l4proto tcp tcp dport 443 drop`,
		`iifname "br-lan" udp dport 443 drop`,
		`iifname "br-lan" drop`,
		`oifname "pppoe-wan" ip daddr @authenticated_ips accept`,
		`oifname "pppoe-wan" drop`,
	}
	prev := -1
	for _, m := range markers {
		idx := strings.Index(chain, m)
		if idx < 0 {
			t.Fatalf("missing rule %q in forward_guard:\n%s", m, chain)
		}
		if idx <= prev {
			t.Fatalf("rule %q out of order (idx=%d prev=%d) in forward_guard:\n%s", m, idx, prev, chain)
		}
		prev = idx
	}
}

func TestCaptiveDNSConfig(t *testing.T) {
	o := &openwrtPlatform{
		lanInterface: "br-lan",
		lanSubnet:    "192.168.1.1/24",
	}
	cfg := o.captiveDNSConfig()
	if !strings.Contains(cfg, "dhcp-option-force=114,http://192.168.1.1/cgi-bin/capport-api.sh") {
		t.Fatalf("missing DHCP option 114 in:\n%s", cfg)
	}
	if !strings.Contains(cfg, "address=/login.net/192.168.1.1") {
		t.Fatalf("missing login.net address rule in:\n%s", cfg)
	}

	empty := &openwrtPlatform{lanInterface: "br-lan"}
	if got := empty.captiveDNSConfig(); got != "" {
		t.Fatalf("expected empty config for empty subnet, got %q", got)
	}

	dir := t.TempDir()
	// Verify captive config lives separately from family filter config.
	famConf := filepath.Join(dir, "superwifi-family.conf")
	if err := os.WriteFile(famConf, []byte("server=1.1.1.3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := o.writeCaptiveDNS(dir)
	if err != nil || !changed {
		t.Fatalf("first writeCaptiveDNS: changed=%v err=%v", changed, err)
	}
	changed, err = o.writeCaptiveDNS(dir)
	if err != nil || changed {
		t.Fatalf("second writeCaptiveDNS should be idempotent: changed=%v err=%v", changed, err)
	}
	o.lanSubnet = "10.10.0.1/24"
	changed, err = o.writeCaptiveDNS(dir)
	if err != nil || !changed {
		t.Fatalf("updated IP writeCaptiveDNS should report changed: changed=%v err=%v", changed, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, captiveDNSFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "10.10.0.1/cgi-bin/capport-api.sh") || !strings.Contains(string(raw), "address=/login.net/10.10.0.1") {
		t.Fatalf("unexpected updated config:\n%s", string(raw))
	}
	if fam, err := os.ReadFile(famConf); err != nil || string(fam) != "server=1.1.1.3\n" {
		t.Fatalf("family filter config was altered: %q err=%v", string(fam), err)
	}
}

func TestParseDefaultRouteInterface(t *testing.T) {
	sample := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"br-lan\t0001A8C0\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n" +
		"pppoe-wan\t00000000\t01010101\t0003\t0\t0\t0\t00000000\t0\t0\t0\n"
	if got := parseDefaultRouteInterface(sample); got != "pppoe-wan" {
		t.Fatalf("expected pppoe-wan, got %q", got)
	}
}
