package validate

import "net"

// blockedNets: rentang khusus yang tidak boleh dijangkau lewat URL dari pihak luar (anti-SSRF), selain yang
// sudah dicakup net.IP (loopback, privat, link-local, multicast, unspecified).
var blockedNets = mustCIDRs(
	// IPv4
	"0.0.0.0/8",       // "this network"
	"100.64.0.0/10",   // CGNAT
	"192.0.0.0/24",    // IETF protocol assignments
	"192.0.2.0/24",    // dokumentasi (TEST-NET-1)
	"198.18.0.0/15",   // benchmark
	"198.51.100.0/24", // dokumentasi (TEST-NET-2)
	"203.0.113.0/24",  // dokumentasi (TEST-NET-3)
	"240.0.0.0/4",     // reserved + broadcast
	// IPv6
	"100::/64",       // discard-only
	"2001::/32",      // Teredo
	"2001:db8::/32",  // dokumentasi
	"64:ff9b:1::/48", // NAT64 local-use
	"fec0::/10",      // site-local (deprecated)
)

func mustCIDRs(list ...string) []*net.IPNet {
	out := make([]*net.IPNet, len(list))
	for i, c := range list {
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			panic(err)
		}
		out[i] = n
	}
	return out
}

// IsInternalIP: loopback, privat (RFC 1918/ULA), link-local, CGNAT, unspecified, multicast, rentang khusus
// (lihat blockedNets), atau alamat IPv6 yang membungkus IPv4 internal (IPv4-mapped, IPv4-compatible,
// NAT64 64:ff9b::/96, 6to4 2002::/16) — tujuan yang tidak boleh dijangkau lewat URL dari pihak luar.
func IsInternalIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		return internalV4(v4)
	}
	ip = ip.To16()
	if ip == nil {
		return true
	}
	// IPv4 yang disisipkan di alamat IPv6: periksa ulang sebagai IPv4
	switch {
	case isZero(ip[:12]): // ::a.b.c.d (IPv4-compatible), termasuk :: dan ::1
		return true
	case isNAT64(ip):
		return internalV4(net.IP(ip[12:16]))
	case ip[0] == 0x20 && ip[1] == 0x02: // 6to4: IPv4 di byte 2..5
		return internalV4(net.IP(ip[2:6]))
	}
	return internalCommon(ip)
}

func internalV4(v4 net.IP) bool { return internalCommon(v4) }

func internalCommon(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	for _, n := range blockedNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func isZero(b []byte) bool {
	for _, x := range b {
		if x != 0 {
			return false
		}
	}
	return true
}

// isNAT64: well-known prefix 64:ff9b::/96.
func isNAT64(ip net.IP) bool {
	return ip[0] == 0x00 && ip[1] == 0x64 && ip[2] == 0xff && ip[3] == 0x9b && isZero(ip[4:12])
}
