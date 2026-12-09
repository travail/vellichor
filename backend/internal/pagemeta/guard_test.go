package pagemeta

import (
	"net/netip"
	"testing"
)

func TestDefaultCheck(t *testing.T) {
	tests := []struct {
		addr    string
		allowed bool
	}{
		// IPv4 that must be rejected: every range in deniedIPv4, at both ends.
		{"0.0.0.0:443", false},
		{"0.255.255.255:443", false},
		{"10.0.0.1:443", false},
		{"10.255.255.255:443", false},
		{"100.64.0.1:443", false},
		{"100.127.255.255:443", false},
		{"127.0.0.1:443", false},
		{"127.255.255.255:443", false},
		{"169.254.169.254:443", false},
		{"172.16.0.1:443", false},
		{"172.31.255.255:443", false},
		{"192.0.0.1:443", false},
		{"192.0.2.1:443", false},
		{"192.88.99.1:443", false},
		{"192.168.0.1:443", false},
		{"198.18.0.1:443", false},
		{"198.19.255.255:443", false},
		{"198.51.100.1:443", false},
		{"203.0.113.1:443", false},
		{"224.0.0.1:443", false},
		{"240.0.0.1:443", false},
		{"255.255.255.255:443", false},
		// IPv4 just outside those ranges is allowed.
		{"100.63.255.255:443", true},
		{"100.128.0.1:443", true},
		{"172.15.255.255:443", true},
		{"172.32.0.1:443", true},
		{"198.17.255.255:443", true},
		{"198.20.0.1:443", true},
		{"93.184.216.34:443", true},
		{"93.184.216.34:80", true},
		// IPv4-mapped IPv6 is judged as the IPv4 address.
		{"[::ffff:127.0.0.1]:443", false},
		{"[::ffff:10.0.0.1]:443", false},
		{"[::ffff:93.184.216.34]:443", true},
		// IPv6 outside 2000::/3 is rejected, whatever it is.
		{"[::]:443", false},
		{"[::1]:443", false},
		{"[64:ff9b::7f00:1]:443", false}, // NAT64 embedding 127.0.0.1
		{"[100::1]:443", false},
		{"[4000::1]:443", false},
		{"[5f00::1]:443", false}, // SRv6
		{"[fc00::1]:443", false},
		{"[fd00::1]:443", false},
		{"[fe80::1]:443", false},
		{"[fec0::1]:443", false},
		{"[ff02::1]:443", false},
		{"[1fff::1]:443", false}, // just below 2000::/3
		// Inside 2000::/3 but carved out.
		{"[2001::1]:443", false},
		{"[2001:1ff::1]:443", false},
		{"[2001:db8::1]:443", false},
		{"[2002:7f00:1::1]:443", false}, // 6to4 embedding 127.0.0.1
		{"[3fff::1]:443", false},
		{"[3fff:fff::1]:443", false},
		// Public IPv6 is allowed, including just outside the carved ranges.
		{"[2001:200::1]:443", true},
		{"[2606:4700::1111]:443", true},
		{"[2606:4700:10::ac42:93f3]:443", true},
		{"[3fff:1000::1]:443", true},
		{"[3ffe::1]:443", true},
		// Only ports 80 and 443 are allowed.
		{"93.184.216.34:8080", false},
		{"93.184.216.34:22", false},
		{"93.184.216.34:0", false},
		{"[2606:4700::1111]:8443", false},
	}
	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			ap, err := netip.ParseAddrPort(tt.addr)
			if err != nil {
				t.Fatalf("bad test address: %v", err)
			}
			err = defaultCheck(ap)
			if tt.allowed && err != nil {
				t.Errorf("defaultCheck(%s) = %v, want nil", tt.addr, err)
			}
			if !tt.allowed && err == nil {
				t.Errorf("defaultCheck(%s) = nil, want an error", tt.addr)
			}
		})
	}
}
