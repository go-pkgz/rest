package realip

import (
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
)

// GetTrusted returns the client IP of the request, taking it from the forwarding headers only when the
// direct peer, the address in RemoteAddr, is one of the trusted proxies. Any other peer is known by its
// own address, whatever headers it sent.
//
// From a trusted peer, X-Real-IP is taken as sent when it is an IP address, private addresses and those
// of trusted proxies included: the proxy sets it to the address it accepted the connection from.
// Without it, X-Forwarded-For is read right to left, all its header lines as one list: each entry that
// is a trusted proxy is skipped and the first other entry is the client. If every entry is trusted, the
// leftmost one is. An empty or malformed entry ends the walk at the peer, so a client cannot lead it
// past such an entry to a forged one. With neither header the peer's own address is used.
// CF-Connecting-IP is never read: a proxy passes it on from any client.
//
// The address returned for the peer is bare, without the port. An error means RemoteAddr holds no IP.
// With no trusted proxies every request gets its peer's address.
func GetTrusted(r *http.Request, trustedProxies []*net.IPNet) (string, error) {
	peer := peerIP(r.RemoteAddr)
	if peer == nil {
		return "", fmt.Errorf("no valid ip found in %q", r.RemoteAddr)
	}
	if !contains(trustedProxies, peer) {
		return peer.String(), nil
	}

	if xRealIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); net.ParseIP(xRealIP) != nil {
		return xRealIP, nil
	}

	// a client can send the header on a line of its own, the lines are one list in the order received
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	client := ""
	for _, hop := range slices.Backward(hops) {
		hop = strings.TrimSpace(hop)
		ip := net.ParseIP(hop)
		if ip == nil { // malformed or empty entry, or no header at all
			return peer.String(), nil
		}
		if !contains(trustedProxies, ip) {
			return hop, nil
		}
		client = hop
	}
	return client, nil
}

// ParseTrustedProxies parses a list of trusted proxies for GetTrusted. Each entry is a CIDR, such as
// 172.16.0.0/12, or a bare IP, which stands for that one host. Blank entries are skipped; a malformed
// entry is an error, so a typo cannot quietly leave a proxy untrusted. A list of blank entries only
// gives nil.
func ParseTrustedProxies(entries []string) ([]*net.IPNet, error) {
	var res []*net.IPNet
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if !strings.Contains(e, "/") { // bare IP, a single host
			ip := net.ParseIP(e)
			if ip == nil {
				return nil, fmt.Errorf("invalid trusted proxy %q", e)
			}
			// the network is built from the normalized IP, so a v4-mapped IPv6 address such as
			// ::ffff:10.0.0.1 gives the /32 host and not the ::/32 range
			bits := 128
			if v4 := ip.To4(); v4 != nil {
				ip, bits = v4, 32
			}
			res = append(res, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		_, network, err := net.ParseCIDR(e)
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy CIDR %q: %w", e, err)
		}
		res = append(res, network)
	}
	return res, nil
}

// TrustsAnyPeer reports whether the list holds a catch-all network, one that covers every IPv4 or every
// IPv6 address, such as 0.0.0.0/0, ::/0 or the v4-mapped ::ffff:0.0.0.0/96. Such a network trusts the
// forwarding headers of every client and so lets any client choose its address.
func TrustsAnyPeer(trustedProxies []*net.IPNet) bool {
	for _, n := range trustedProxies {
		if ones, _ := n.Mask.Size(); ones == 0 || n.Contains(net.IPv4zero) && n.Contains(net.IPv4bcast) {
			return true
		}
	}
	return false
}

// peerIP extracts the IP from a "host:port" or bare-host RemoteAddr, or returns nil
func peerIP(remoteAddr string) net.IP {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr // may be a bare IP without a port
	}
	return net.ParseIP(host)
}

// contains reports whether ip is in any of the networks
func contains(networks []*net.IPNet, ip net.IP) bool {
	for _, n := range networks {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}
