package kernel

import "context"

// mockPlatform is the lab profile: no nft, no tc, no TLS, fake MACs
// (loopback appears as the single device 02:00:7f:00:00:01 / 127.0.0.1).
type mockPlatform struct{}

func (m *mockPlatform) Profile() string { return "mock/v1" }
func (m *mockPlatform) IsMock() bool     { return true }

func (m *mockPlatform) DeviceIdent(ip string) (string, string) {
	host := splitHostPort(ip)
	if strings2loopback(host) {
		return "02:00:7f:00:00:01", "127.0.0.1"
	}
	return macOf(ip), host
}

func strings2loopback(host string) bool {
	return len(host) > 0 && (host == "::1" || (len(host) >= 4 && host[:4] == "127.") || host == "localhost")
}

func (m *mockPlatform) Setup(ctx context.Context) error                  { return nil }
func (m *mockPlatform) Teardown(ctx context.Context) error               { return nil }
func (m *mockPlatform) Admit(ctx context.Context, mac, ip string, ttl int) error { return nil }
func (m *mockPlatform) Release(ctx context.Context, mac, ip string) error       { return nil }
func (m *mockPlatform) Shape(ctx context.Context, ip string, s Shaper) error     { return nil }
func (m *mockPlatform) Unshape(ctx context.Context, ip string) error             { return nil }
func (m *mockPlatform) Stats(ctx context.Context) (map[string]uint64, map[string]uint64) {
	return map[string]uint64{}, map[string]uint64{}
}
func (m *mockPlatform) Rebuild(ctx context.Context) error                        { return nil }
func (m *mockPlatform) ApplyFamilyFilter(ctx context.Context, on bool, p string) error { return nil }
