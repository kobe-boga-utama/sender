package validate

import (
	"net"
	"testing"
)

func TestIsInternalIP(t *testing.T) {
	internal := []string{
		"127.0.0.1", "10.0.0.5", "172.16.1.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "0.0.0.0", "0.1.2.3",
		"198.18.0.1", "192.0.0.8", "240.0.0.1", "255.255.255.255", "::1", "::", "fe80::1", "fd00::1", "::ffff:10.0.0.1",
		"::10.0.0.5", "64:ff9b::a00:5", "64:ff9b::7f00:1", "64:ff9b::c0a8:1", "2002:a00:5::1", "2002:7f00:1::", "2001:0:4136:e378:8000:63bf:3fff:fdd2",
		"64:ff9b:1::1", "2001:db8::1", "ff02::1",
	}
	for _, s := range internal {
		if !IsInternalIP(net.ParseIP(s)) {
			t.Errorf("%s harus dianggap internal", s)
		}
	}
	public := []string{"8.8.8.8", "1.1.1.1", "93.184.216.34", "2606:4700:4700::1111", "64:ff9b::808:808", "2002:808:808::1"}
	for _, s := range public {
		if IsInternalIP(net.ParseIP(s)) {
			t.Errorf("%s harus dianggap publik", s)
		}
	}
	if !IsInternalIP(nil) {
		t.Error("nil harus ditolak")
	}
}
