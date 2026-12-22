package kernel

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// openwrtPlatform drives the real router: nftables + HTB/IFB via tc.
// The ruleset mirrors the shipped templates (PRD §6) — same set names,
// chains, hooks, priorities, timeouts and meter configuration.
type openwrtPlatform struct {
	lanInterface string
	lanSubnet    string
	wanInterface string
	adminMACs    []string
	allowMACs    []string
	manageRoot   bool
	portalPort   int
	mu           sync.Mutex
	classToIP    map[string]string
}

func (o *openwrtPlatform) Profile() string {
	if _, err := os.Stat("/etc/openwrt_release"); err == nil {
		return "openwrt/25.12/htb-ifb-hash-v2"
	}
	return "openwrt/htb-ifb-hash-v2"
}
func (o *openwrtPlatform) IsMock() bool { return false }

func (o *openwrtPlatform) DeviceIdent(ip string) (string, string) {
	host := splitHostPort(ip)
	if parsed := net.ParseIP(host); parsed != nil {
		if ip4 := parsed.To4(); ip4 != nil {
			host = ip4.String()
		}
	}
	if mac := o.lookupMAC(host); mac != "" {
		return mac, host
	}
	return host, host
}

func (o *openwrtPlatform) lookupMAC(ip string) string {
	if ip == "" {
		return ""
	}
	if raw, err := os.ReadFile("/proc/net/arp"); err == nil {
		if mac := parseARPMAC(string(raw), ip, o.lanInterface); mac != "" {
			return mac
		}
	}
	if out, err := exec.Command("ip", "neigh", "show", ip).Output(); err == nil {
		if mac := parseIPNeighMAC(string(out)); mac != "" {
			return mac
		}
	}
	return ""
}

func validMAC(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || s == "00:00:00:00:00:00" {
		return ""
	}
	if hw, err := net.ParseMAC(s); err == nil && len(hw) == 6 {
		return s
	}
	return ""
}

func parseARPMAC(table, targetIP, preferDev string) string {
	fallback := ""
	lines := strings.Split(table, "\n")
	for i := 1; i < len(lines); i++ {
		fields := strings.Fields(lines[i])
		if len(fields) < 6 || fields[0] != targetIP || fields[2] == "0x0" {
			continue
		}
		mac := validMAC(fields[3])
		if mac == "" {
			continue
		}
		if preferDev != "" && fields[5] == preferDev {
			return mac
		}
		if fallback == "" {
			fallback = mac
		}
	}
	return fallback
}

func parseIPNeighMAC(out string) string {
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		for i := 0; i < len(fields)-1; i++ {
			if fields[i] == "lladdr" {
				if mac := validMAC(fields[i+1]); mac != "" {
					return mac
				}
			}
		}
	}
	return ""
}

func run(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %s: %w", name, strings.Join(args, " "), strings.TrimSpace(string(out)), err)
	}
	return nil
}

func (o *openwrtPlatform) ifbDevice() string { return "ifb4" + o.lanInterface }

func (o *openwrtPlatform) lanIP() string {
	subnet := strings.TrimSpace(o.lanSubnet)
	if i := strings.Index(subnet, "/"); i > 0 {
		return subnet[:i]
	}
	return subnet
}

const captiveDNSFile = "superwifi-captive.conf"

// captiveDNSConfig renders the superwifid/bagod-managed dnsmasq snippet for
// RFC 8910 DHCP Option 114 and login.net resolution.
func (o *openwrtPlatform) captiveDNSConfig() string {
	ip := o.lanIP()
	if ip == "" {
		return ""
	}
	return fmt.Sprintf("# managed by superwifid (captive portal)\ndhcp-option-force=114,http://%s/cgi-bin/capport-api.sh\naddress=/login.net/%s\n", ip, ip)
}

func (o *openwrtPlatform) writeCaptiveDNS(dir string) (bool, error) {
	cfg := o.captiveDNSConfig()
	if cfg == "" {
		return false, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	conf := filepath.Join(dir, captiveDNSFile)
	if prev, err := os.ReadFile(conf); err == nil && string(prev) == cfg {
		return false, nil
	}
	if err := os.WriteFile(conf, []byte(cfg), 0o644); err != nil {
		return false, err
	}
	return true, nil
}

func (o *openwrtPlatform) applyCaptiveDNS(ctx context.Context) error {
	changed, err := o.writeCaptiveDNS("/etc/dnsmasq.d")
	if err != nil {
		return err
	}
	if changed {
		_ = run(ctx, "/etc/init.d/dnsmasq", "restart")
	}
	return nil
}

func (o *openwrtPlatform) removeCaptiveDNS(ctx context.Context) {
	conf := filepath.Join("/etc/dnsmasq.d", captiveDNSFile)
	if err := os.Remove(conf); err == nil {
		_ = run(ctx, "/etc/init.d/dnsmasq", "restart")
	}
}

// detectWAN resolves the active Layer-3 outbound WAN interface on OpenWrt
// (e.g. pppoe-wan, eth1, eth0.2) from default route or ubus, falling back to eth1.
func (o *openwrtPlatform) detectWAN() string {
	if o.wanInterface != "" {
		return o.wanInterface
	}
	if raw, err := os.ReadFile("/proc/net/route"); err == nil {
		if iface := parseDefaultRouteInterface(string(raw)); iface != "" && iface != o.lanInterface {
			return iface
		}
	}
	if out, err := exec.Command("sh", "-c", `ubus call network.interface.wan status 2>/dev/null | jsonfilter -e '@.l3_device' 2>/dev/null`).Output(); err == nil {
		if iface := strings.TrimSpace(string(out)); iface != "" && iface != o.lanInterface {
			return iface
		}
	}
	return "eth1"
}

func parseDefaultRouteInterface(routeTable string) string {
	lines := strings.Split(routeTable, "\n")
	for i := 1; i < len(lines); i++ {
		fields := strings.Fields(lines[i])
		if len(fields) >= 2 && fields[1] == "00000000" {
			return fields[0]
		}
	}
	return ""
}

// gateMark is the ct-mark bit used for bypass connections.
const gateMark = 0x100

// nftRuleset renders the two tables verbatim.
func (o *openwrtPlatform) nftRuleset() string {
	ttl := 20
	set := func(macs []string) string {
		if len(macs) == 0 {
			return ""
		}
		return "elements = { " + strings.Join(macs, ", ") + " }"
	}
	admin := set(o.adminMACs)
	allow := set(o.allowMACs)
	lan := o.lanInterface
	wan := o.detectWAN()
	port := o.portalPort
	if port == 0 {
		port = 8080
	}
	return fmt.Sprintf(`
table inet superwifi_dns {
 set admin_macs { type ether_addr; %[1]s }
 chain dns_redirect {
  type nat hook prerouting priority -100; policy accept;
  iifname "%[2]s" ether saddr @admin_macs return
  iifname "%[2]s" udp dport 53 redirect to :53
  iifname "%[2]s" tcp dport 53 redirect to :53
 }
 chain dot_block {
  type filter hook forward priority -20; policy accept;
  iifname "%[2]s" ether saddr @admin_macs return
  iifname "%[2]s" tcp dport 853 reject with tcp reset
  iifname "%[2]s" udp dport 853 drop
 }
}
table inet superwifi {
 set authenticated { type ether_addr . ipv4_addr; flags timeout; timeout %[3]ds; }
 set authenticated_ips { type ipv4_addr; flags timeout; timeout %[3]ds; }
 set allow_macs { type ether_addr; %[4]s }
 set admin_macs { type ether_addr; %[1]s }
 chain forward_guard {
  type filter hook forward priority -10; policy accept;
  iifname "%[2]s" ether saddr @allow_macs ct mark set ct mark | %#[6]x accept
  oifname "%[5]s" ct mark & %#[6]x == %#[6]x accept
  iifname "%[2]s" meta nfproto ipv6 drop
  oifname "%[2]s" meta nfproto ipv6 drop
  iifname "%[2]s" ether saddr . ip saddr @authenticated accept
  iifname "%[2]s" meta l4proto tcp tcp dport 443 drop
  iifname "%[2]s" udp dport 443 drop
  iifname "%[2]s" drop
  oifname "%[5]s" ip daddr @authenticated_ips accept
  oifname "%[5]s" drop
 }
 chain captive_http {
  type nat hook prerouting priority -101; policy accept;
  iifname "%[2]s" meta nfproto ipv4 tcp dport 80 fib daddr type local redirect to :%[8]d
  iifname "%[2]s" ether saddr @allow_macs return
  iifname "%[2]s" ether saddr . ip saddr @authenticated return
  iifname "%[2]s" meta nfproto ipv4 tcp dport 80 redirect to :%[8]d
  iifname "%[2]s" meta nfproto ipv4 tcp dport %[8]d ct state new meter sw_portal_ratelimit { ip saddr timeout 60s limit rate over 120/minute burst 60 packets } drop
 }
 chain admin_guard {
  type filter hook input priority 5; policy accept;
  iifname "%[2]s" tcp dport { 22, 443 } ether saddr != @admin_macs drop
 }
}
`, admin, lan, ttl, allow, wan, gateMark, gateMark, port)
}

func (o *openwrtPlatform) setupNft(ctx context.Context) error {
	_ = run(ctx, "nft", "delete", "table", "inet", "superwifi")
	_ = run(ctx, "nft", "delete", "table", "inet", "superwifi_dns")
	tmp := "/tmp/.bago-nft.rules"
	if err := os.WriteFile(tmp, []byte(o.nftRuleset()), 0o600); err != nil {
		return err
	}
	if err := run(ctx, "nft", "-f", tmp); err != nil {
		return err
	}
	return os.Remove(tmp)
}

func (o *openwrtPlatform) setupTc(ctx context.Context) error {
	lan := o.lanInterface
	ifb := o.ifbDevice()
	if o.manageRoot {
		_ = run(ctx, "tc", "qdisc", "del", "dev", lan, "root")
		if err := run(ctx, "tc", "qdisc", "replace", "dev", lan, "root", "handle", "1:", "htb", "default", "10"); err != nil {
			return fmt.Errorf("htb root qdisc missing on %s: %w", lan, err)
		}
	}
	if err := run(ctx, "ip", "link", "add", "dev", ifb, "type", "ifb"); err != nil {
		_ = err // already exists
	}
	if err := run(ctx, "ip", "link", "set", "dev", ifb, "up"); err != nil {
		return err
	}
	_ = run(ctx, "tc", "qdisc", "del", "dev", ifb, "root")
	if err := run(ctx, "tc", "qdisc", "replace", "dev", ifb, "root", "handle", "1:", "htb", "default", "10"); err != nil {
		return fmt.Errorf("htb root qdisc missing on %s: %w", ifb, err)
	}
	if err := run(ctx, "ip", "link", "set", "dev", ifb, "txqueuelen", "1000"); err != nil {
		return err
	}
	// arp tuning on the LAN bridge
	_ = run(ctx, "sysctl", "-q", "-w", "net.ipv4.conf."+lan+".arp_ignore=1")
	_ = run(ctx, "sysctl", "-q", "-w", "net.ipv4.conf."+lan+".arp_announce=2")
	// mirror LAN ingress onto the IFB for download shaping
	_ = run(ctx, "tc", "qdisc", "del", "dev", lan, "ingress")
	_ = run(ctx, "tc", "qdisc", "add", "dev", lan, "handle", "ffff:", "ingress")
	_ = run(ctx, "tc", "filter", "add", "dev", lan, "parent", "ffff:", "protocol", "ip", "u32",
		"match", "u32", "0", "0", "action", "mirred", "egress", "redirect", "dev", ifb)
	return nil
}

func (o *openwrtPlatform) Setup(ctx context.Context) error {
	if err := o.setupNft(ctx); err != nil {
		return err
	}
	if err := o.applyCaptiveDNS(ctx); err != nil {
		return err
	}
	return o.setupTc(ctx)
}

func (o *openwrtPlatform) Teardown(ctx context.Context) error {
	_ = run(ctx, "nft", "delete", "table", "inet", "superwifi")
	_ = run(ctx, "nft", "delete", "table", "inet", "superwifi_dns")
	o.removeCaptiveDNS(ctx)
	if o.manageRoot {
		_ = run(ctx, "tc", "qdisc", "del", "dev", o.lanInterface, "root")
		_ = run(ctx, "tc", "qdisc", "del", "dev", o.lanInterface, "ingress")
	}
	_ = run(ctx, "ip", "link", "del", "dev", o.ifbDevice())
	return nil
}

// AdminMACSyncer is optionally implemented by platforms that enforce admin_macs live.
type AdminMACSyncer interface {
	SyncAdminMACs(ctx context.Context, add, remove []string) error
}

// SyncAdminMACs updates the in-memory list and live nft admin_macs sets
// in both inet superwifi and inet superwifi_dns without restarting the daemon.
func (o *openwrtPlatform) SyncAdminMACs(ctx context.Context, add, remove []string) error {
	cur := make([]string, 0, len(o.adminMACs)+len(add))
	seen := map[string]bool{}
	rmSet := map[string]bool{}
	for _, m := range remove {
		rmSet[strings.ToLower(strings.TrimSpace(m))] = true
	}
	for _, m := range o.adminMACs {
		k := strings.ToLower(strings.TrimSpace(m))
		if k != "" && !rmSet[k] && !seen[k] {
			seen[k] = true
			cur = append(cur, k)
		}
	}
	for _, m := range add {
		k := strings.ToLower(strings.TrimSpace(m))
		if k != "" && !seen[k] {
			seen[k] = true
			cur = append(cur, k)
		}
	}
	o.adminMACs = cur

	var firstErr error
	for _, tbl := range []string{"superwifi", "superwifi_dns"} {
		for _, m := range add {
			k := validMAC(m)
			if k == "" {
				continue
			}
			if err := run(ctx, "nft", "add", "element", "inet", tbl, "admin_macs", "{", k, "}"); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		for _, m := range remove {
			k := validMAC(m)
			if k == "" {
				continue
			}
			_ = run(ctx, "nft", "delete", "element", "inet", tbl, "admin_macs", "{", k, "}")
		}
	}
	return firstErr
}

// Admit installs the short-lived authentication gates for (mac, ip).
func (o *openwrtPlatform) Admit(ctx context.Context, mac, ip string, ttl int) error {
	if err := run(ctx, "nft", "add", "element", "inet", "superwifi", "authenticated",
		"{", mac+" . "+ip, "timeout", strconv.Itoa(ttl)+"s", "}"); err != nil {
		return err
	}
	return run(ctx, "nft", "add", "element", "inet", "superwifi", "authenticated_ips", "{", ip, "timeout", strconv.Itoa(ttl)+"s", "}")
}

func (o *openwrtPlatform) Release(ctx context.Context, mac, ip string) error {
	_ = run(ctx, "nft", "delete", "element", "inet", "superwifi", "authenticated", "{", mac+" . "+ip, "}")
	_ = run(ctx, "nft", "delete", "element", "inet", "superwifi", "authenticated_ips", "{", ip, "}")
	return nil
}

func classHex(ip string) string {
	octs := strings.Split(ip, ".")
	if len(octs) != 4 {
		return "10"
	}
	last, _ := strconv.ParseInt(octs[3], 10, 64)
	return fmt.Sprintf("%x", (last+1)*16)
}

func (o *openwrtPlatform) Shape(ctx context.Context, ip string, s Shaper) error {
	major := classHex(ip)
	type lane struct {
		dev   string
		rate  int
		match string
	}
	// On OpenWrt:
	//   - br-lan egress is traffic sent TO the client (Download -> match ip dst)
	//   - ifb4br-lan (mirrored from br-lan ingress) is traffic FROM the client (Upload -> match ip src)
	lanes := []lane{
		{o.lanInterface, s.DownloadBps, "dst"},
		{o.ifbDevice(), s.UploadBps, "src"},
	}
	for _, l := range lanes {
		class := fmt.Sprintf("1:%s", major)
		rate := l.rate
		if rate <= 0 {
			rate = 100_000_000
		}
		if err := run(ctx, "tc", "class", "replace", "dev", l.dev, "parent", "1:", "classid", class, "htb",
			"rate", fmt.Sprintf("%dbit", rate), "ceil", fmt.Sprintf("%dbit", rate), "burst", "32k", "cburst", "32k"); err != nil {
			return err
		}
		if err := run(ctx, "tc", "qdisc", "replace", "dev", l.dev, "parent", class, "handle", major+":", "fq_codel"); err != nil {
			if err := run(ctx, "tc", "qdisc", "replace", "dev", l.dev, "parent", class, "handle", major+":", "sfq"); err != nil {
				return fmt.Errorf("(fq_codel or sfq) could not be attached under %s on %s: %w", class, l.dev, err)
			}
		}
		if err := run(ctx, "tc", "filter", "replace", "dev", l.dev, "parent", "1:", "prio", "1",
			"protocol", "ip", "u32", "ht", "800::", "match", "ip", l.match, ip+"/32", "classid", class); err != nil {
			return err
		}
	}
	o.mu.Lock()
	if o.classToIP == nil {
		o.classToIP = map[string]string{}
	}
	o.classToIP[major] = ip
	o.mu.Unlock()
	return nil
}

func (o *openwrtPlatform) Unshape(ctx context.Context, ip string) error {
	major := classHex(ip)
	class := fmt.Sprintf("1:%s", major)
	for _, dev := range []string{o.lanInterface, o.ifbDevice()} {
		_ = run(ctx, "tc", "qdisc", "del", "dev", dev, "parent", class)
		_ = run(ctx, "tc", "class", "del", "dev", dev, "classid", class)
	}
	o.mu.Lock()
	delete(o.classToIP, major)
	o.mu.Unlock()
	return nil
}

func parseTCClassSent(raw string, classToIP map[string]string) map[string]uint64 {
	out := map[string]uint64{}
	var current string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "class htb 1:") {
			parts := strings.Fields(line)
			if len(parts) >= 3 {
				current = strings.TrimPrefix(parts[2], "1:")
			} else {
				current = ""
			}
		} else if strings.HasPrefix(line, "Sent ") && current != "" {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if n, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
					if ip, ok := classToIP[current]; ok && ip != "" {
						out[ip] = n
					}
				}
			}
		}
	}
	return out
}

func (o *openwrtPlatform) Stats(ctx context.Context) (map[string]uint64, map[string]uint64) {
	o.mu.Lock()
	mapping := make(map[string]string, len(o.classToIP))
	for k, v := range o.classToIP {
		mapping[k] = v
	}
	o.mu.Unlock()

	collect := func(dev string) map[string]uint64 {
		cmd := exec.CommandContext(ctx, "tc", "-s", "class", "show", "dev", dev)
		raw, err := cmd.Output()
		if err != nil {
			return map[string]uint64{}
		}
		return parseTCClassSent(string(raw), mapping)
	}
	// br-lan egress = download to clients; ifb4br-lan = upload from clients.
	down := collect(o.lanInterface)
	up := collect(o.ifbDevice())
	return down, up
}

func (o *openwrtPlatform) Rebuild(ctx context.Context) error {
	o.mu.Lock()
	o.classToIP = map[string]string{}
	o.mu.Unlock()
	_ = run(ctx, "nft", "flush", "set", "inet", "superwifi", "authenticated")
	_ = run(ctx, "nft", "flush", "set", "inet", "superwifi", "authenticated_ips")
	return o.Setup(ctx)
}

// FamilyProviders maps provider keys to dnsmasq resolvers (family filter).
var FamilyProviders = map[string]struct {
	Label     string
	Resolvers []string
	DoH       string
}{
	"cleanbrowsing": {Label: "CleanBrowsing Family", Resolvers: []string{"185.228.168.168", "185.228.169.168"}, DoH: "https://doh.cleanbrowsing.org/dns-query"},
	"cloudflare":   {Label: "Cloudflare", Resolvers: []string{"1.1.1.3"}, DoH: "https://cloudflare-dns.com"},
	"adguard":      {Label: "AdGuard", Resolvers: []string{"94.140.14.15", "94.140.15.16"}, DoH: "https://dns.adguard-dns.com/dns-query"},
	"opendns":      {Label: "OpenDNS FamilyShield", Resolvers: []string{"208.67.222.123", "208.67.220.123"}, DoH: "https://doh.opendns.com"},
}

// FamilyProviderValid guards against unknown providers.
func FamilyProviderValid(key string) bool { _, ok := FamilyProviders[key]; return ok }

func (o *openwrtPlatform) ApplyFamilyFilter(ctx context.Context, enabled bool, provider string) error {
	conf := "/etc/dnsmasq.d/superwifi-family.conf"
	if !enabled {
		_ = os.Remove(conf)
	} else {
		p, ok := FamilyProviders[provider]
		if !ok {
			return fmt.Errorf("unknown family filter provider")
		}
		var b strings.Builder
		for _, r := range p.Resolvers {
			b.WriteString("server=" + r + "\n")
		}
		b.WriteString("server=" + p.DoH + "\n")
		if err := os.MkdirAll("/etc/dnsmasq.d", 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(conf, []byte(b.String()), 0o644); err != nil {
			return err
		}
	}
	_ = run(ctx, "/etc/init.d/dnsmasq", "restart")
	return nil
}
