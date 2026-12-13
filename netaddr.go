package randomizer

import (
	"encoding/binary"
	"net"
	"net/netip"
)

// Addr returns a random address of the selected kind as a [netip.Addr].
// It allocates nothing.
func (g NetworkGenerator) Addr(kind IPKind) netip.Addr {
	var buf [net.IPv6len]byte
	b := buf[:ipLen(kind)]
	if g.provider == nil {
		fillIP(b, kind, fastProvider{})
	} else {
		g.fillIP(b, kind)
	}
	if len(b) == net.IPv4len {
		return netip.AddrFrom4([net.IPv4len]byte(b))
	}
	return netip.AddrFrom16(buf)
}

// Prefix returns a random network prefix as a [netip.Prefix].
// It clamps IPv4 prefix lengths to [0, 32] and IPv6 prefix lengths to [0, 128]
// and allocates nothing.
func (g NetworkGenerator) Prefix(kind CIDRKind, bits uint8) netip.Prefix {
	bits, n := prefixLen(kind, bits)
	var buf [net.IPv6len]byte
	b := buf[:n]
	g.fillPrefix(b, kind, bits)
	if n == net.IPv4len {
		return netip.PrefixFrom(netip.AddrFrom4([net.IPv4len]byte(b)), int(bits))
	}
	return netip.PrefixFrom(netip.AddrFrom16(buf), int(bits))
}

// AddrIn returns a uniform random address inside the prefix. It returns the zero
// [netip.Addr] when the prefix is invalid and allocates nothing.
func (g NetworkGenerator) AddrIn(prefix netip.Prefix) netip.Addr {
	if !prefix.IsValid() {
		return netip.Addr{}
	}
	bits := prefix.Bits()
	addr := prefix.Addr()
	if bits == addr.BitLen() {
		return addr
	}
	if addr.Is4() {
		base := addr.As4()
		putIPv4(base[:], g.hostIPv4(binary.BigEndian.Uint32(base[:]), ^uint32(0)<<(32-bits)))
		return netip.AddrFrom4(base)
	}
	base := addr.As16()
	hiMask, loMask := ipv6Mask(uint8(bits))
	g.fillHostIPv6(base[:], base[:], hiMask, loMask)
	return netip.AddrFrom16(base)
}
