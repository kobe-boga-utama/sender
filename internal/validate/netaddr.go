package validate

import "net"

var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// IsInternalIP: loopback, privat (RFC 1918/ULA), link-local, CGNAT, unspecified, multicast, atau
// alamat 0.0.0.0/8 — tujuan yang tidak boleh dijangkau lewat URL dari pihak luar (anti-SSRF).
func IsInternalIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
		if ip[0] == 0 || cgnat.Contains(ip) {
			return true
		}
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
}
