package realip

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// a trusted proxy's request carries headers the proxy wrote next to headers the client sent. The address
// has to come from the former only: X-Real-IP as the proxy set it, or the entries the trusted proxies
// appended to X-Forwarded-For. 8.8.8.8 and 9.9.9.9 stand for what a client forged.
func TestGetTrusted(t *testing.T) {
	trusted, err := ParseTrustedProxies([]string{"172.16.0.0/12", "2001:db8::/32"})
	require.NoError(t, err)

	const proxyV4, proxyV6 = "172.18.0.18:5555", "[2001:db8::5]:5555"
	tests := []struct {
		name    string
		peer    string
		prefer  bool     // with PreferXRealIP
		xRealIP []string // one element per header line
		xff     []string // one element per header line
		cfIP    string
		want    string
		wantErr bool
	}{
		// X-Forwarded-For only, the default
		{name: "trusted v4 peer, X-Forwarded-For", peer: proxyV4, xff: []string{"8.8.8.8"}, want: "8.8.8.8"},
		{name: "trusted v6 peer, X-Forwarded-For", peer: proxyV6, xff: []string{"8.8.8.8"}, want: "8.8.8.8"},
		{name: "trusted peer without forwarding headers gives its own address", peer: proxyV4, want: "172.18.0.18"},
		{name: "trusted peer without a port", peer: "172.18.0.18", xff: []string{"8.8.8.8"}, want: "8.8.8.8"},
		{name: "X-Real-IP passed on from the client is not read",
			peer: proxyV4, xRealIP: []string{"127.0.0.1"}, xff: []string{"203.0.113.7"}, want: "203.0.113.7"},
		{name: "X-Real-IP alone is not read", peer: proxyV4, xRealIP: []string{"8.8.8.8"}, want: "172.18.0.18"},
		{name: "forged entry ahead of the proxy's in X-Forwarded-For",
			peer: proxyV4, xff: []string{"8.8.8.8, 203.0.113.7"}, want: "203.0.113.7"},
		{name: "forged CF-Connecting-IP", peer: proxyV4, xff: []string{"203.0.113.7"}, cfIP: "9.9.9.9", want: "203.0.113.7"},
		{name: "forged X-Forwarded-For on a line of its own ahead of the proxy's line",
			peer: proxyV4, xff: []string{"8.8.8.8", "203.0.113.7"}, want: "203.0.113.7"},
		{name: "CF-Connecting-IP alone is not read", peer: proxyV4, cfIP: "9.9.9.9", want: "172.18.0.18"},
		{name: "X-Forwarded-For through two trusted proxies",
			peer: proxyV4, xff: []string{"8.8.8.8, 198.51.100.4, 172.18.0.7"}, want: "198.51.100.4"},
		{name: "X-Forwarded-For with trusted addresses only gives the leftmost",
			peer: proxyV4, xff: []string{"172.18.0.9, 172.18.0.7"}, want: "172.18.0.9"},
		{name: "malformed entry at the end of X-Forwarded-For gives the proxy's address",
			peer: proxyV4, xff: []string{"8.8.8.8, unknown"}, want: "172.18.0.18"},
		{name: "empty entry at the end of X-Forwarded-For gives the proxy's address",
			peer: proxyV4, xff: []string{"8.8.8.8,"}, want: "172.18.0.18"},
		{name: "malformed entry behind a trusted one gives the proxy's address",
			peer: proxyV4, xff: []string{"8.8.8.8, unknown, 172.18.0.7"}, want: "172.18.0.18"},
		{name: "v6 proxy and v6 addresses in X-Forwarded-For",
			peer: proxyV6, xff: []string{"2001:4860:4860::8888, 2a00:1450:4001::1, 2001:db8::7"}, want: "2a00:1450:4001::1"},
		{name: "untrusted peer sending all three headers is known by its own address",
			peer: "203.0.113.9:1234", xRealIP: []string{"8.8.8.8"}, xff: []string{"8.8.8.8"}, cfIP: "9.9.9.9",
			want: "203.0.113.9"},
		{name: "untrusted v6 peer", peer: "[2a00:1450:4001::9]:1234", xff: []string{"8.8.8.8"}, want: "2a00:1450:4001::9"},
		{name: "unparseable peer is an error", peer: "garbage", xff: []string{"8.8.8.8"}, wantErr: true},
		{name: "empty peer is an error", peer: "", xff: []string{"8.8.8.8"}, wantErr: true},

		// with PreferXRealIP
		{name: "X-Real-IP set by the proxy, client entry ahead of the proxy's in X-Forwarded-For", prefer: true,
			peer: proxyV4, xRealIP: []string{"203.0.113.7"}, xff: []string{"8.8.8.8, 203.0.113.7"}, want: "203.0.113.7"},
		{name: "proxy sets X-Real-IP only and relays the client's X-Forwarded-For", prefer: true,
			peer: proxyV4, xRealIP: []string{"203.0.113.7"}, xff: []string{"8.8.8.8"}, cfIP: "9.9.9.9", want: "203.0.113.7"},
		{name: "X-Real-IP inside the trusted range, forged X-Forwarded-For", prefer: true,
			peer: proxyV4, xRealIP: []string{"172.18.0.1"}, xff: []string{"8.8.8.8, 172.18.0.1"}, want: "172.18.0.1"},
		{name: "X-Real-IP inside the trusted range, forged CF-Connecting-IP", prefer: true,
			peer: proxyV4, xRealIP: []string{"172.18.0.1"}, xff: []string{"172.18.0.1"}, cfIP: "9.9.9.9", want: "172.18.0.1"},
		{name: "private X-Real-IP outside the trusted range, forged X-Forwarded-For", prefer: true,
			peer: proxyV4, xRealIP: []string{"192.168.1.20"}, xff: []string{"8.8.8.8, 192.168.1.20"}, want: "192.168.1.20"},
		{name: "X-Real-IP with spaces", prefer: true, peer: proxyV4, xRealIP: []string{"  203.0.113.7 "}, want: "203.0.113.7"},
		{name: "v4-mapped X-Real-IP is kept as the proxy wrote it", prefer: true,
			peer: proxyV4, xRealIP: []string{"::ffff:203.0.113.7"}, want: "::ffff:203.0.113.7"},
		{name: "X-Real-IP that is not an address is passed over for X-Forwarded-For", prefer: true,
			peer: proxyV4, xRealIP: []string{"unknown"}, xff: []string{"8.8.8.8, 203.0.113.7"}, want: "203.0.113.7"},
		{name: "two X-Real-IP lines, the client's and the proxy's, are passed over for X-Forwarded-For", prefer: true,
			peer: proxyV4, xRealIP: []string{"127.0.0.1", "203.0.113.7"}, xff: []string{"203.0.113.7"}, want: "203.0.113.7"},
		{name: "v6 proxy, X-Real-IP set by the proxy", prefer: true,
			peer: proxyV6, xRealIP: []string{"2a00:1450:4001::1"}, xff: []string{"8.8.8.8, 2a00:1450:4001::1"}, cfIP: "9.9.9.9",
			want: "2a00:1450:4001::1"},
		{name: "untrusted peer, X-Real-IP is not read", prefer: true,
			peer: "203.0.113.9:1234", xRealIP: []string{"8.8.8.8"}, want: "203.0.113.9"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
			req.RemoteAddr = tt.peer
			for _, line := range tt.xRealIP {
				req.Header.Add("X-Real-IP", line)
			}
			for _, line := range tt.xff {
				req.Header.Add("X-Forwarded-For", line)
			}
			if tt.cfIP != "" {
				req.Header.Set("CF-Connecting-IP", tt.cfIP)
			}
			var opts []TrustedOption
			if tt.prefer {
				opts = append(opts, PreferXRealIP())
			}
			got, err := GetTrusted(req, trusted, opts...)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}

	t.Run("no trusted proxies gives the peer's address", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
		req.RemoteAddr = "172.18.0.18:5555"
		req.Header.Set("X-Real-IP", "8.8.8.8")
		req.Header.Set("X-Forwarded-For", "8.8.8.8")
		got, err := GetTrusted(req, nil, PreferXRealIP())
		require.NoError(t, err)
		assert.Equal(t, "172.18.0.18", got)
	})
}

func TestParseTrustedProxies(t *testing.T) {
	t.Run("cidr, bare v4, bare v6, blanks", func(t *testing.T) {
		got, err := ParseTrustedProxies([]string{"172.16.0.0/12", " 10.0.0.1 ", "", "2001:db8::/32", "2001:db8::1"})
		require.NoError(t, err)
		require.Len(t, got, 4)
		assert.True(t, got[0].Contains(net.ParseIP("172.18.0.5")))
		assert.True(t, got[1].Contains(net.ParseIP("10.0.0.1")))
		assert.False(t, got[1].Contains(net.ParseIP("10.0.0.2")), "a bare IP is a single host")
		assert.True(t, got[2].Contains(net.ParseIP("2001:db8::1")))
		assert.True(t, got[3].Contains(net.ParseIP("2001:db8::1")))
		assert.False(t, got[3].Contains(net.ParseIP("2001:db8::2")), "a bare v6 IP is a single host")
	})
	t.Run("v4-mapped IPv6 bare entry resolves to the v4 host", func(t *testing.T) {
		got, err := ParseTrustedProxies([]string{"::ffff:10.0.0.1"})
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.True(t, got[0].Contains(net.ParseIP("10.0.0.1")), "the intended /32 host")
		assert.False(t, got[0].Contains(net.ParseIP("10.0.0.2")), "not a wider range")
	})
	t.Run("malformed entry is an error", func(t *testing.T) {
		_, err := ParseTrustedProxies([]string{"172.16.0.0/12", "nonsense"})
		require.Error(t, err)
		_, err = ParseTrustedProxies([]string{"10.0.0.0/999"})
		require.Error(t, err)
	})
	t.Run("all blank gives nil", func(t *testing.T) {
		got, err := ParseTrustedProxies([]string{"", "  "})
		require.NoError(t, err)
		assert.Nil(t, got)
	})
}

func TestTrustsAnyPeer(t *testing.T) {
	catchAll := func(entries ...string) bool {
		networks, err := ParseTrustedProxies(entries)
		require.NoError(t, err)
		return TrustsAnyPeer(networks)
	}
	assert.True(t, catchAll("10.0.0.0/8", "0.0.0.0/0"), "v4 catch-all")
	assert.True(t, catchAll("::/0"), "v6 catch-all")
	assert.True(t, catchAll("::ffff:0.0.0.0/96"), "v4-mapped catch-all, every IPv4 address")
	assert.True(t, catchAll("0.0.0.0/0"), "v4 catch-all alone")
	assert.False(t, catchAll("::ffff:10.0.0.0/104"), "a v4-mapped range is not catch-all")
	assert.False(t, catchAll("0.0.0.0/1", "128.0.0.0/2"), "wide ranges short of every address are not catch-all")
	assert.False(t, catchAll("172.16.0.0/12", "10.0.0.5"), "scoped ranges are not catch-all")
	assert.False(t, catchAll(), "empty is not catch-all")
}
