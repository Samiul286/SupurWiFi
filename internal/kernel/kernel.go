// Package kernel abstracts the platform enforcement layer: device identity,
// nftables admission gates and HTB/IFB traffic shaping. On the mock platform
// everything is a no-op so the product can run in a lab without root.
package kernel

import (
        "context"
        "net"
        "strings"
)

// Shaper is a per-IP traffic class.
type Shaper struct {
        DownloadBps int
        UploadBps   int
}

// Platform is what the engine sees of the machine.
type Platform interface {
        // Profile is the detected platform profile key, e.g.
        // "openwrt/25.12/htb-ifb-hash-v2" or "mock/v1".
        Profile() string
        // IsMock reports the lab profile (no TLS, fake MACs).
        IsMock() bool
        // DeviceIdent resolves the client MAC + IP of an HTTP request.
        DeviceIdent(ip string) (mac, displayIP string)
        // Setup establishes the nft tables and the qdisc tree (idempotent).
        Setup(ctx context.Context) error
        // Teardown removes all kernel state.
        Teardown(ctx context.Context) error
        // Admit installs the 20 s gates for (mac, ip).
        Admit(ctx context.Context, mac, ip string, ttlSeconds int) error
        // Release drops the gates of a device.
        Release(ctx context.Context, mac, ip string) error
        // Shape installs per-IP rate classes (rate=ceil=package speed).
        Shape(ctx context.Context, ip string, s Shaper) error
        // Unshape removes the classes of an IP.
        Unshape(ctx context.Context, ip string) error
        // Stats polls per-IP byte counters since the previous poll.
        Stats(ctx context.Context) (down, up map[string]uint64)
        // Rebuild reconciles the full tree (sw reload, LAN ifup).
        Rebuild(ctx context.Context) error
        // ApplyFamilyFilter writes the dnsmasq family-filter config.
        ApplyFamilyFilter(ctx context.Context, enabled bool, provider string) error
}

// For returns the platform implementation named by the config.
func For(name, lanInterface, lanSubnet string, adminMACs, allowMACs []string, manageRootQdisc bool, portalPort int) Platform {
        if name == "mock" {
                return &mockPlatform{}
        }
        return &openwrtPlatform{
                lanInterface: lanInterface,
                lanSubnet:    lanSubnet,
                adminMACs:    adminMACs,
                allowMACs:    allowMACs,
                manageRoot:   manageRootQdisc,
                portalPort:   portalPort,
        }
}

// splitHostPort is a tolerant "host:port" splitter.
func splitHostPort(addr string) string {
        if host, _, err := net.SplitHostPort(addr); err == nil {
                return host
        }
        return addr
}

func macOf(ip string) string {
        host := splitHostPort(ip)
        if strings.HasPrefix(host, "127.") || host == "::1" {
                // loopback is a single fake device in the mock lab
                return "02:00:7f:00:00:01"
        }
        parsed := net.ParseIP(host)
        if parsed == nil {
                return "02:00:00:00:00:01"
        }
        b := parsed.To4()
        if b == nil {
                return "02:00:00:00:00:01"
        }
        return "02:00:" + macByte(b[0]) + ":" + macByte(b[1]) + ":" + macByte(b[2]) + ":" + macByte(b[3])
}

const hexDigits = "0123456789abcdef"

func macByte(b byte) string {
        return string([]byte{hexDigits[b>>4], hexDigits[b&0xf]})
}
