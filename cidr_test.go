package randomizer_test

import (
	"bytes"
	"net"
	"net/netip"
	"slices"
	"sync"
	"testing"

	"github.com/colduction/randomizer-go"
)

func TestNetworkCIDR(t *testing.T) {
	cases := []struct {
		kind       randomizer.CIDRKind
		prefix     uint8
		ipLen      int
		maskBits   int
		maskLength int
	}{
		{randomizer.IPv4CIDR, 24, net.IPv4len, 24, 32},
		{randomizer.IPv4CIDR, 13, net.IPv4len, 13, 32},
		{randomizer.IPv4CIDR, 0, net.IPv4len, 0, 32},
		{randomizer.IPv4CIDR, 40, net.IPv4len, 32, 32},
		{randomizer.IPv6CIDR, 48, net.IPv6len, 48, 128},
		{randomizer.IPv6CIDR, 61, net.IPv6len, 61, 128},
		{randomizer.IPv6CIDR, 200, net.IPv6len, 128, 128},
	}
	for _, tc := range cases {
		for range 20 {
			ipNet := randomizer.Network.CIDR(tc.kind, tc.prefix)
			if ipNet == nil || len(ipNet.IP) != tc.ipLen {
				t.Fatalf("CIDR(%v, %d) = %v, want IP len %d", tc.kind, tc.prefix, ipNet, tc.ipLen)
			}
			ones, bits := ipNet.Mask.Size()
			if ones != tc.maskBits || bits != tc.maskLength {
				t.Fatalf("CIDR(%v, %d) mask = %d/%d, want %d/%d", tc.kind, tc.prefix, ones, bits, tc.maskBits, tc.maskLength)
			}
			for i, b := range ipNet.IP {
				if b&^ipNet.Mask[i] != 0 {
					t.Fatalf("CIDR(%v, %d) host bit set in byte %d", tc.kind, tc.prefix, i)
				}
			}
		}
	}
}

func TestNetworkPrefixBits(t *testing.T) {
	raw := [16]byte{0xab, 0xcd, 0xef, 0x01, 0x23, 0x45, 0x67, 0x89, 0x98, 0x76, 0x54, 0x32, 0x10, 0xfe, 0xdc, 0xba}
	for _, kind := range []randomizer.CIDRKind{randomizer.IPv4CIDR, randomizer.IPv6CIDR, randomizer.IPv6ULAPrefix, 255} {
		for length := range 256 {
			base := netip.AddrFrom4([4]byte(raw[:4]))
			bits := min(length, 32)
			switch kind {
			case randomizer.IPv6CIDR:
				base = netip.AddrFrom16(raw)
				bits = min(length, 128)
			case randomizer.IPv6ULAPrefix:
				var ula [16]byte
				ula[0] = 0xfd
				copy(ula[1:6], raw[:5])
				base = netip.AddrFrom16(ula)
				bits = 48
			}
			want := netip.PrefixFrom(base, bits).Masked()
			r := bytes.NewReader(raw[:])
			g := randomizer.FromReader(r)
			consumed := (bits + 63) / 64 * 8
			prefix := g.Network.Prefix(kind, uint8(length))
			if prefix != want || len(raw)-r.Len() != consumed {
				t.Fatalf("Prefix(%d,%d) = %v, consumed %d bytes, want %v and %d bytes", kind, length, prefix, len(raw)-r.Len(), want, consumed)
			}
			r.Reset(raw[:])
			network := g.Network.CIDR(kind, uint8(length))
			if !slices.Equal(network.IP, want.Addr().AsSlice()) || !slices.Equal(network.Mask, net.CIDRMask(bits, base.BitLen())) || len(raw)-r.Len() != consumed {
				t.Fatalf("CIDR(%d,%d) = %v, consumed %d bytes, want %v and %d bytes", kind, length, network, len(raw)-r.Len(), want, consumed)
			}
		}
	}
}

func TestNetworkHostBits(t *testing.T) {
	for _, base := range []netip.Addr{netip.MustParseAddr("10.37.171.254"), netip.MustParseAddr("2001:db8:3210:fedc:1234:5678:9abc:def0")} {
		for bits := 0; bits <= base.BitLen(); bits++ {
			prefix := netip.PrefixFrom(base, bits)
			network := &net.IPNet{IP: base.AsSlice(), Mask: net.CIDRMask(bits, base.BitLen())}
			for _, word := range []uint64{0, ^uint64(0)} {
				want := prefix.Masked().Addr().AsSlice()
				if word != 0 {
					for i := range want {
						want[i] |= ^network.Mask[i]
					}
				}
				count := (base.BitLen() - bits + 63) / 64
				src := newSeqProvider(t, word, word)
				g := randomizer.FromSource(src)
				got := g.Network.AddrIn(prefix)
				if !slices.Equal(got.AsSlice(), want) || src.i != count {
					t.Fatalf("AddrIn(%v) = %v, took %d words, want %v and %d words", prefix, got, src.i, net.IP(want), count)
				}
				src = newSeqProvider(t, word, word)
				gotIP := randomizer.FromSource(src).Network.IPInCIDR(nil, network)
				if !slices.Equal(gotIP, want) || src.i != count {
					t.Fatalf("IPInCIDR(%v) = %v, took %d words, want %v and %d words", network, gotIP, src.i, net.IP(want), count)
				}
			}
		}
	}
}

func TestNetworkIPv6ULAPrefix(t *testing.T) {
	ipNet := randomizer.Network.CIDR(randomizer.IPv6ULAPrefix, 0)
	if ipNet == nil || len(ipNet.IP) != net.IPv6len || ipNet.IP[0] != 0xfd || ipNet.IP.To4() != nil {
		t.Fatalf("CIDR(IPv6ULAPrefix) = %v, want fd00::/8 IPv6", ipNet)
	}
	for i := 6; i < net.IPv6len; i++ {
		if ipNet.IP[i] != 0 {
			t.Fatalf("CIDR(IPv6ULAPrefix) host bit set in byte %d", i)
		}
	}
	ones, bits := ipNet.Mask.Size()
	if ones != 48 || bits != 128 {
		t.Fatalf("CIDR(IPv6ULAPrefix) mask = %d/%d, want 48/128", ones, bits)
	}
}

func TestNetworkIPInCIDR(t *testing.T) {
	_, ip4Net, _ := net.ParseCIDR("192.168.1.0/24")
	_, ip6Net, _ := net.ParseCIDR("2001:db8::/32")
	for range 100 {
		var buf [16]byte
		ip4 := randomizer.Network.IPInCIDR(buf[:0], ip4Net)
		if ip4 == nil || !ip4Net.Contains(ip4) || &ip4[0] != &buf[0] {
			t.Fatalf("IPInCIDR IPv4 = %v, want address inside %v using caller buffer", ip4, ip4Net)
		}
		ip6 := randomizer.Network.IPInCIDR(buf[:0], ip6Net)
		if ip6 == nil || !ip6Net.Contains(ip6) || &ip6[0] != &buf[0] {
			t.Fatalf("IPInCIDR IPv6 = %v, want address inside %v using caller buffer", ip6, ip6Net)
		}
	}
	if got := randomizer.Network.IPInCIDR(nil, nil); got != nil {
		t.Fatalf("IPInCIDR(nil) = %v, want nil", got)
	}
	if got := randomizer.Network.IPInCIDR(nil, &net.IPNet{IP: net.IPv4(1, 2, 3, 4), Mask: net.CIDRMask(8, 16)}); got != nil {
		t.Fatalf("IPInCIDR with 2-byte mask = %v, want nil", got)
	}
}

func TestNetworkIPInCIDRUnmaskedBase(t *testing.T) {
	cases := []*net.IPNet{
		{IP: net.IPv4(10, 1, 2, 3).To4(), Mask: net.CIDRMask(24, 32)},
		{IP: net.ParseIP("2001:db8::1"), Mask: net.CIDRMask(64, 128)},
	}
	for _, ipNet := range cases {
		var set, clear bool
		for range 200 {
			ip := randomizer.Network.IPInCIDR(nil, ipNet)
			if !ipNet.Contains(ip) {
				t.Fatalf("IPInCIDR(%v) = %v outside network", ipNet, ip)
			}
			if ip[len(ip)-1]&1 != 0 {
				set = true
			} else {
				clear = true
			}
		}
		if !set || !clear {
			t.Fatalf("IPInCIDR(%v) never varied the lowest host bit", ipNet)
		}
	}
}

func BenchmarkNetworkCIDR(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		benchIPNet = randomizer.Network.CIDR(randomizer.IPv6CIDR, 48)
	}
}

func BenchmarkNetworkIPInCIDR6(b *testing.B) {
	_, ipNet, _ := net.ParseCIDR("2001:db8::/32")
	b.ReportAllocs()
	for b.Loop() {
		benchIP = randomizer.Network.IPInCIDR(benchBuffer[:0], ipNet)
	}
}

func TestNetworkIPInCIDRMappedIPv4(t *testing.T) {
	g := randomizer.FromSource(fixedProvider(0x0123456789abcdef))
	for _, address := range []net.IP{{10, 1, 2, 3}, net.ParseIP("::ffff:10.1.2.3")} {
		for _, mask := range []net.IPMask{net.CIDRMask(0, 32), net.CIDRMask(24, 32), net.CIDRMask(0, 128), net.CIDRMask(80, 128), net.CIDRMask(120, 128), net.CIDRMask(128, 128)} {
			network := &net.IPNet{IP: address, Mask: mask}
			got := g.Network.IPInCIDR(nil, network)
			if len(got) != net.IPv4len || !network.Contains(got) {
				t.Fatalf("IPInCIDR(%v) = %v, want 4-byte IPv4 inside network", network, got)
			}
		}
	}
}

func TestNetworkConcurrentIPv6(t *testing.T) {
	for _, g := range []*randomizer.Generator{randomizer.NewSecure(), randomizer.NewSeeded([32]byte{1})} {
		var group sync.WaitGroup
		for range 4 {
			group.Go(func() {
				var buf [16]byte
				for _, length := range []uint8{0, 1, 63, 64, 65, 127, 128} {
					prefix := g.Network.Prefix(randomizer.IPv6CIDR, length)
					if got := g.Network.AddrIn(prefix); !prefix.Contains(got) {
						t.Errorf("AddrIn(%v) = %v", prefix, got)
					}
					network := g.Network.CIDR(randomizer.IPv6CIDR, length)
					if got := g.Network.IPInCIDR(buf[:0], network); !network.Contains(got) {
						t.Errorf("IPInCIDR(%v) = %v", network, got)
					}
				}
			})
		}
		group.Wait()
	}
}
