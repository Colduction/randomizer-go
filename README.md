# randomizer-go

[![Go Reference](https://pkg.go.dev/badge/github.com/colduction/randomizer-go.svg)](https://pkg.go.dev/github.com/colduction/randomizer-go)
[![Go version](https://img.shields.io/github/go-mod/go-version/colduction/randomizer-go)](./go.mod)
[![Dependencies: none](https://img.shields.io/badge/dependencies-none-brightgreen)](./go.mod)
[![GitHub License](https://img.shields.io/github/license/Colduction/randomizer-go)](./LICENSE)

`randomizer` generates numbers, byte strings, network addresses, and telecom identifiers. It also shuffles slices and draws uniform or weighted samples. Use the package functions for fast draws, `NewSeeded` for reproducible tests, and `NewSecure` for secrets.

[Quick start](#quick-start) · [Numbers](#numbers) · [Words](#words) · [Sampling](#sampling) · [Network](#network) · [Telecom](#telecom) · [Benchmarks](PERFORMANCE.md)

## Installation

The package requires Go 1.27.5 or later and uses only the standard library.

```sh
go get github.com/colduction/randomizer-go@latest
```

## Quick start

This program rolls six dice and generates a test hostname and an IPv4 documentation address. Run it twice with the same seed to reproduce the results.

```go
package main

import (
	"fmt"

	"github.com/colduction/randomizer-go"
)

func main() {
	r := randomizer.NewSeeded([32]byte{42})
	var rolls [6]uint8
	r.FillRange(rolls[:], 1, 7)
	fmt.Println(rolls)

	host := r.Word.String(randomizer.LowerAlphabet, 8) + ".example"
	fmt.Println(host, r.Network.Addr(randomizer.IPv4Documentation))
}
```

## Choosing a source

Each constructor below returns a `*randomizer.Rand`. Its numeric and sampling methods have package-level equivalents. The `Word`, `Network`, and `Telecom` fields use the same source as the receiver.

| Use                 | Constructor             | Source                                                                                                     |
| ------------------- | ----------------------- | ---------------------------------------------------------------------------------------------------------- |
| General use         | `NewFast()`             | The same [`math/rand/v2`](https://pkg.go.dev/math/rand/v2) source as the package functions                 |
| Secrets             | `NewSecure()`           | [`crypto/rand`](https://pkg.go.dev/crypto/rand) with no fallback                                           |
| Repeatable tests    | `NewSeeded(seed)`       | ChaCha8 initialized with all 32 seed bytes, including an all-zero seed                                     |
| Custom random words | `New(src)`              | [`rand.Source`](https://pkg.go.dev/math/rand/v2#Source) with `Uint64() uint64`                             |
| Custom bytes        | `NewFromReader(reader)` | [`io.Reader`](https://pkg.go.dev/io#Reader) with [`io.ReadFull`](https://pkg.go.dev/io#ReadFull) semantics |

The zero value of `Rand` and methods on a nil `*Rand` use the fast source. Use a non-nil pointer to access fields. Equal seeds and the same sequence of calls reproduce results within one version. A different package version, call order, or batch size may change the sequence. Random values can repeat.

### Standard library integration

A `*randomizer.Rand` implements both `math/rand/v2.Source` and `io.Reader`. With `"math/rand/v2"` imported as `rand`, you can pass a PCG into `randomizer` and use the same stream for a standard normal draw.

```go
r := randomizer.New(rand.NewPCG(1, 2))
normal := rand.New(r).NormFloat64()
fmt.Println(normal, r.Range(-10, 11))

var data [16]byte
if _, err := r.Read(data[:]); err != nil {
	panic(err)
}
fmt.Printf("%x\n", data)
```

`New(src)` consumes no words during construction. Reading bytes from a word source emits each word in little-endian order and discards any unused tail.

`NewFromReader(reader).Read(dst)` requests exactly `len(dst)` bytes and returns the count and error. Other generation methods panic on a failed read and may leave partial output. If you pass a reader-backed generator to `New`, its `Uint64` method must supply a complete word even for a one-byte read and can panic on a short read.

Both input constructors panic on a nil interface or a nil `*Rand`. Other typed nil sources and readers are invalid. Uniform sampling requires independent, uniform random words. A reader that stalls or a source that produces only rejected values can block progress.

### Concurrent use

Share a generator or its handles across goroutines with separate output storage. Keep the fields unchanged while sharing. Copies share the underlying stream. Wrap each mutable source or reader once, then use it only through the generator. Avoid callbacks from the source into the same generator, which can deadlock. A `Shuffle` swap callback runs outside the source lock.

## Numbers

| Operation                        | Result                                                                                |
| -------------------------------- | ------------------------------------------------------------------------------------- |
| `Int()`, `Int32()`, `Int64()`    | Nonnegative `int`, `int32`, or `int64`                                                |
| `Uint()`, `Uint32()`, `Uint64()` | Full range of the corresponding unsigned type                                         |
| `Integer[T]()`                   | Full range of `T`, including negative values for signed integers                      |
| `IntN(n)`, `N(n)`                | Uniform in `[0, n)`. `IntN` takes an `int` and `N` preserves the bound's integer type |
| `Range(lo, hi)`                  | Uniform in `[lo, hi)` with reversed bounds swapped                                    |
| `Float32()`, `Float64()`         | Uniform on a 24-bit or 53-bit grid in `[0, 1)`                                        |

`Integers` includes signed and unsigned integers, `uintptr`, and named types with those underlying types. A generator's `Integer[uint32]()` uses the low half of one 64-bit draw. `Uint32()` takes the high half from a word source or four little-endian bytes from a reader.

```go
type Shard uint16
fmt.Println(randomizer.IntN(10), randomizer.N(Shard(64)))
fmt.Println(randomizer.Integer[int8](), randomizer.Range(-20, 21))
```

### Bulk fills

Fill existing storage to amortize source access. `Fill` uses the entire integer range, `FillN(dst, n)` draws from `[0, n)`, and `FillRange` uses the same half-open interval as `Range`. These calls can pack multiple results into a single draw.

```go
r := randomizer.NewFast()
var ids [256]uint64
var scores [256]int16
var fractions [256]float64
r.Fill(ids[:])
r.FillN(scores[:128], 100)
r.FillRange(scores[128:], -50, 51)
r.FillFloat64(fractions[:])
fmt.Println(ids[0], scores[0], scores[128], fractions[0])
```

`FillFloat32` and `FillFloat64` use the same grids as the scalar functions. Equal range endpoints give a constant without consuming randomness. `N`, `IntN`, and `FillN` panic on a nonpositive bound, even for an empty fill. Valid empty fills consume no randomness. Bounded draws use [multiplication with rejection](https://arxiv.org/abs/1805.10941) and [batched range reduction](https://arxiv.org/abs/2408.06213) to avoid modulo bias.

## Words

Lengths count bytes. `String` returns a string, `Bytes` returns a new byte slice, and `Append` extends the caller's slice while preserving its prefix. Assign the returned slice because the buffer may grow.

```go
r := randomizer.NewSecure()
token := r.Word.String(randomizer.Base64URLAlphabet, 32)
fmt.Println(len(token))

buf := make([]byte, 0, 20)
buf = append(buf, "id-"...)
words := randomizer.Word.WithMode(randomizer.NoAdjacentRepeats)
buf = words.Append(buf, randomizer.AlphaNumericAlphabet, 16)
fmt.Println(string(buf))
```

`IndependentSymbols` draws each byte with replacement. `WithMode` returns a copy. `NoAdjacentRepeats` excludes the previous generated byte and ignores any existing destination prefix. Unknown modes select `IndependentSymbols` and unknown alphabets select `DecimalAlphabet`.

| Constant               | Bytes                                    |
| ---------------------- | ---------------------------------------- |
| `DecimalAlphabet`      | `0-9`                                    |
| `HexLowerAlphabet`     | `0-9a-f`                                 |
| `HexUpperAlphabet`     | `0-9A-F`                                 |
| `OctalAlphabet`        | `0-7`                                    |
| `LowerAlphabet`        | `a-z`                                    |
| `UpperAlphabet`        | `A-Z`                                    |
| `AlphaAlphabet`        | `a-zA-Z`                                 |
| `AlphaNumericAlphabet` | `0-9a-zA-Z`                              |
| `Base32Alphabet`       | RFC 4648 base32 without padding          |
| `Base64URLAlphabet`    | RFC 4648 URL-safe base64 without padding |

### Custom dictionaries

`Custom`, `CustomBytes`, and `AppendCustom` accept strings, byte slices, and named types based on either. They sample individual bytes, so a UTF-8 dictionary can produce invalid UTF-8. Byte dictionaries may overlap the destination. Sampling uses their original contents without retaining them.

```go
type Alphabet []byte
letters := Alphabet("AABC")
words := randomizer.Word.WithMode(randomizer.NoAdjacentRepeats)
fmt.Println(words.Custom(letters, 8))
fmt.Println(string(words.CustomBytes("AABC", 8)))
dst := words.AppendCustom([]byte("id-"), letters, 8)
fmt.Println(string(dst))
```

Each dictionary position has equal weight. In `"AABC"`, the first draw picks `A` with probability `1/2` and `B` or `C` with probability `1/4` each. With `NoAdjacentRepeats`, after `A` the next draw picks `B` or `C` equally. After `B`, the probabilities are `2/3` for `A` and `1/3` for `C`. Large dictionaries can use direct draws or cumulative weights over at most 256 distinct bytes.

For a generic method value, specify the dictionary type, as in `draw := randomizer.Word.Custom[string]`.

An empty dictionary or nonpositive length returns `""`, `nil`, or the unchanged append destination. The same applies to a single distinct byte under `NoAdjacentRepeats` when more than one byte is requested. For a nil dictionary, use `words.Custom([]byte(nil), 8)` or `words.Custom[[]byte](nil, 8)` so Go can determine the type.

## Sampling

### Shuffling and sampling without replacement

```go
r := randomizer.NewSeeded([32]byte{7})
colors := []string{"red", "green", "blue"}
r.ShuffleSlice(colors)
fmt.Println(colors, r.Perm(5))

var selected [5]int
if err := r.SampleIndices(selected[:], 1_000_000); err != nil {
	panic(err)
}
fmt.Println(selected)
```

- `ShuffleSlice(values)` permutes one slice in place using constant extra space. Empty and one-element slices consume no randomness.
- `Shuffle(n, swap)` follows the standard library callback signature. Use it to keep multiple slices aligned. Each callback runs after the draw releases its lock.
- `Perm(n)` allocates a permutation of `[0, n)`. `Perm(0)` returns a non-nil empty slice. Negative sizes panic in `Perm` and `Shuffle`.
- `SampleIndices(dst, population)` gives each ordered sample of distinct indices in `[0, population)` equal probability. A negative population or oversized sample returns `ErrInvalidSample` before changing the destination or drawing randomness.

```go
names := []string{"red", "green", "blue"}
codes := []int{1, 2, 3}
randomizer.Shuffle(len(names), func(i, j int) {
	names[i], names[j] = names[j], names[i]
	codes[i], codes[j] = codes[j], codes[i]
})
fmt.Println(names, codes)
```

A full sample uses the destination for the permutation. Partial samples use space proportional to the sample size. Up to 16 indices use [ordered Floyd sampling](https://doi.org/10.1145/30401.315746). Larger partial samples use Fisher-Yates swaps with dense or sparse storage. `ShuffleSlice` batches compatible draws on word sources. On reader-backed streams it [recycles randomness](https://www.cs.cmu.edu/~fsaad/assets/papers/2026-DraperEtAl-SODA.pdf).

### Weighted sampling

Build an immutable [alias table](https://doi.org/10.1109/32.92917) once and share it across draws. The table stores integer thresholds and aliases together and does not retain the input. Construction takes linear time and space. A draw takes expected constant time without allocating.

```go
labels := []string{"red", "green", "blue"}
weights, err := randomizer.NewWeighted([]uint64{1, 3, 0})
if err != nil {
	panic(err)
}
r := randomizer.NewSeeded([32]byte{9})
fmt.Println(labels[weights.Index(r)])
```

This distribution selects red with probability `1/4` and green with probability `3/4`. A zero weight is never selected. `Index(nil)` uses the fast source, while a nil or zero-value `Weighted` returns `-1`.

Empty or all-zero weights return `ErrInvalidWeights`. Totals through `math.MaxUint64` are supported. Larger totals return `ErrWeightOverflow`. When the number of outcomes times the total weight is at most `2^60`, one accepted word can supply the column and threshold. Reader-backed draws make separate choices. Deterministic columns need no separate threshold draw.

## Network

Use `randomizer.Network` for fast draws or `r.Network` for a chosen source. The `netip` methods return values without allocating. The slice-based methods write from the start of the destination and reuse sufficient capacity. Copy any result you need to keep before reusing its buffer.

### IP

```go
var buf [16]byte
ip := randomizer.Network.IP(buf[:0], randomizer.IPv6Public)
addr := randomizer.Network.Addr(randomizer.IPv4Documentation)
fmt.Println(ip, addr)
```

| Family         | Constants                                                                                                                                                                               |
| -------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| IPv4           | `IPv4Any`, `IPv4Private`, `IPv4LinkLocal`, `IPv4Multicast`, `IPv4Public`, `IPv4Loopback`, `IPv4CGNAT`, `IPv4Documentation`                                                              |
| IPv6 unicast   | `IPv6Any`, `IPv6Global`, `IPv6Public`, `IPv6LinkLocal`, `IPv6SiteLocal`, `IPv6UniqueLocal`, `IPv6Private`, `IPv6Documentation`                                                          |
| IPv6 multicast | `IPv6InterfaceLocalMulticast`, `IPv6LinkLocalMulticast`, `IPv6RealmLocalMulticast`, `IPv6AdminLocalMulticast`, `IPv6SiteLocalMulticast`, `IPv6OrgLocalMulticast`, `IPv6GlobalMulticast` |

- `IPv4Private` selects each of the three private blocks with equal probability. `IPv4Documentation` does the same for the three RFC 5737 blocks.
- `IPv4LinkLocal` stays within `169.254.1.0`–`169.254.254.255`. `IPv4CGNAT` selects an address in `100.64.0.0/10`.
- `IPv6LinkLocal` uses `fe80::/64` and a random interface identifier. `IPv6Private` is an alias for `IPv6UniqueLocal`. Multicast kinds set the transient flag and the requested scope.
- `IPv4Public` excludes multicast and [IANA special-purpose IPv4 blocks](https://www.iana.org/assignments/iana-ipv4-special-registry). `IPv6Public` draws from `2000::/3`, excluding [special-purpose IPv6 blocks](https://www.iana.org/assignments/iana-ipv6-special-registry), subnet-router anycast and reserved anycast interface identifiers. Public addresses have no guarantee of assignment or routability.
- Unknown kinds fall back to `IPv4Any` in `IP` and `Addr`.

`IPv6EUI64` combines a prefix with an RFC 4291 modified EUI-64 derived from a 6-byte MAC address or an 8-byte EUI-64. It accepts `IPv6LinkLocal`, `IPv6Global`, `IPv6Public`, `IPv6UniqueLocal`, `IPv6SiteLocal`, and `IPv6Documentation`. Invalid kinds, lengths, and reserved interface identifiers for `IPv6Public` return nil without changing the destination.

```go
mac := net.HardwareAddr{0x00, 0x1a, 0x2b, 0x3c, 0x4d, 0x5e}
fmt.Println(randomizer.Network.IPv6EUI64(nil, randomizer.IPv6LinkLocal, mac))
```

### Hardware

```go
local := randomizer.HardwareOptions{Local: true}
mac := randomizer.Network.Hardware(nil, randomizer.HardwareMAC, local)
prefix := randomizer.HardwareOptions{
	Prefix:     []byte{0x70, 0xb3, 0xd5, 0xa0},
	PrefixBits: 28,
}
mam := randomizer.Network.Hardware(nil, randomizer.HardwareMACPrefix, prefix)
fmt.Println(mac, mam)
```

| Constant                       | Result                                                                                                                                    |
| ------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------- |
| `HardwareMAC`                  | 6 random bytes with `Local` and `Multicast` setting the U/L and I/G bits                                                                  |
| `HardwareMACOUI`               | `OUI` followed by 3 random bytes                                                                                                          |
| `HardwareMACRealOUI`           | An IEEE-registered OUI of a well-known vendor and a random extension outside the Bluetooth inquiry LAP range                              |
| `HardwareMACPrefix`            | The first `PrefixBits` (1–48) bits of `Prefix`, then random bits for MA-L, MA-M, MA-S, and CID assignments                                |
| `HardwareMACAAI`               | IEEE 802c Administratively Assigned Identifier (local unicast, second hex digit `2`)                                                      |
| `HardwareMACELI`               | IEEE 802c Extended Local Identifier from the 24-bit Company ID in `CID` (second hex digit `A`)                                            |
| `HardwareMACSAI`               | IEEE 802c Standard Assigned Identifier (local unicast, second hex digit `E`)                                                              |
| `HardwareEUI64`                | 8 random bytes with the U/L bit set and the I/G bit clear                                                                                 |
| `HardwareEUI64RealOUI`         | An IEEE-registered OUI with a 40-bit extension outside the `ff:fe` and `ff:ff` encapsulation values                                       |
| `HardwareEUI64FromMAC`         | The IEEE EUI-64 encapsulation of `MAC` with `ff fe` inserted after the OUI and U/L bit kept                                               |
| `HardwareModifiedEUI64FromMAC` | The RFC 4291 modified EUI-64 of `MAC`, the IPv6 interface identifier form with the U/L bit inverted                                       |
| `HardwareBluetoothPublic`      | Same as `HardwareMACRealOUI`                                                                                                              |
| `HardwareBluetoothStatic`      | Static random address with top two bits `11`, 46 random bits that are neither all zero nor all one                                        |
| `HardwareBluetoothNRPA`        | Non-resolvable private address with top two bits `00`, 46 random bits that are neither all zero nor all one                               |
| `HardwareBluetoothRPA`         | Resolvable private address with 22-bit `prand` under top bits `01`, then `hash = ah(IRK, prand)` (AES-128) when `IRK` is set, else random |

Invalid options return nil without changing the destination. Source slices may overlap it. Bluetooth addresses use most-significant byte first. A non-nil `IRK` must be exactly 16 bytes. The package caches the AES cipher for the most recent key. Changing keys can allocate.

### Values

```go
port := randomizer.Network.Value(randomizer.RegisteredPort)
vlan := randomizer.Network.Value(randomizer.VLANIDUnreserved)
asn := randomizer.Network.Value(randomizer.ASNPublic)
fmt.Println(port, vlan, asn)
```

`Value` returns a `uint64`. Unknown kinds select `AnyPort`.

| Constant              | Range                                                                                                                               |
| --------------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| `AnyPort`             | `[0, 65535]`                                                                                                                        |
| `PrivilegedPort`      | `[1, 1023]`                                                                                                                         |
| `RegisteredPort`      | `[1024, 49151]`                                                                                                                     |
| `EphemeralPort`       | `[49152, 65535]`                                                                                                                    |
| `VLANID`              | `[0, 4095]`                                                                                                                         |
| `VLANIDUnreserved`    | `[1, 4094]` (802.1Q reserves 0 and 4095)                                                                                            |
| `ASN`                 | `[0, 4294967295]`                                                                                                                   |
| `ASNPublic`           | Assignable 32-bit ASN excluding 0, 23456, 64496–131071, and 4200000000–4294967295 (RFC 5398, 6793, 6996, 7300, 7607, IANA reserved) |
| `ASNPublic16`         | `[1, 64495]` other than 23456                                                                                                       |
| `ASNPrivate16`        | `[64512, 65534]` (RFC 6996)                                                                                                         |
| `ASNPrivate32`        | `[4200000000, 4294967294]` (RFC 6996)                                                                                               |
| `VNI`                 | `[0, 16777215]`                                                                                                                     |
| `FlowLabel`           | `[0, 1048575]`                                                                                                                      |
| `MPLSLabel`           | `[0, 1048575]`                                                                                                                      |
| `MPLSLabelUnreserved` | `[16, 1048575]` (RFC 7274 special-purpose labels 0–15 excluded)                                                                     |
| `IPv6InterfaceID`     | 64-bit interface identifier with U/L and I/G bits clear                                                                             |

### CIDR and hosts

```go
prefix := randomizer.Network.Prefix(randomizer.IPv6CIDR, 56)
host := randomizer.Network.AddrIn(prefix)
fmt.Println(prefix, prefix.Contains(host))

network := randomizer.Network.CIDR(randomizer.IPv4CIDR, 24)
var buf [4]byte
ip := randomizer.Network.IPInCIDR(buf[:0], network)
fmt.Println(network, network.Contains(ip))
```

`Prefix` and `CIDR` clamp IPv4 prefix lengths to `[0, 32]` and IPv6 lengths to `[0, 128]`. `IPv6ULAPrefix` always returns an RFC 4193 `/48` in `fd00::/8`. `AddrIn` and `IPInCIDR` sample uniformly over the entire prefix, including network and broadcast addresses, even if the input has host bits set.

An invalid prefix yields the zero `netip.Addr`. `IPInCIDR` returns nil for a nil network, invalid address, or noncontiguous mask. It permits overlapping source and destination storage and returns four bytes for IPv4-mapped sources.

## Telecom

`Telecom.String` returns a new string. `Telecom.Append` extends a caller-owned slice. Only options relevant to the requested kind are validated. Invalid options return `""` or the unchanged destination without consuming randomness.

```go
test := randomizer.TelecomOptions{Test: true}
imei := randomizer.Telecom.String(randomizer.IMEI, test)
card := randomizer.TelecomOptions{IIN: "8901", Length: 20}
var buf [20]byte
iccid := randomizer.Telecom.Append(buf[:0], randomizer.ICCID, card)
fmt.Println(imei, string(iccid))
```

| Kind     | Result                                                                                                                       |
| -------- | ---------------------------------------------------------------------------------------------------------------------------- |
| `IMEI`   | An 8-digit TAC, 6-digit serial and Luhn check digit                                                                          |
| `IMEISV` | The first 14 IMEI digits followed by a 2-digit software version from `00` to `98`                                            |
| `ICCID`  | `89`, a country code and account digits, followed by a Luhn check digit. The default length is 19 and `Length` accepts 18–20 |
| `MEID`   | 14 uppercase hexadecimal digits with a regional code in `[A0, FF]`                                                           |

A supplied `TAC` overrides `Test`, which otherwise selects the `00` test prefix. A fixed `SVN` must contain two digits and cannot be `99`. A supplied `IIN` replaces the generated ICCID prefix and must start with `89` followed by one to five more digits. These identifiers follow format rules and can repeat.

## OUI Table

`HardwareMACRealOUI`, `HardwareEUI64RealOUI`, and `HardwareBluetoothPublic` select from `oui_table.go`, a generated list of universal unicast OUIs of well-known vendors from the IEEE MA-L registry.

```bash
go generate ./...
```

The generator in `internal/ouigen` downloads the [IEEE MA-L registry](https://standards-oui.ieee.org/oui/oui.csv), keeps up to three distinct universal unicast assignments per allowlisted vendor in ascending order, and rejects missing vendors or conflicting selected assignments.

## References

- Daniel Lemire, [Fast Random Integer Generation in an Interval](https://arxiv.org/abs/1805.10941), ACM TOMACS 29(1), 2019.
- Nevin Brackett-Rozinsky and Daniel Lemire, [Batched Ranged Random Integer Generation](https://arxiv.org/abs/2408.06213), Software: Practice and Experience 55(1), 2025.
- Jon Bentley and Bob Floyd, [A Sample of Brilliance](https://doi.org/10.1145/30401.315746), Communications of the ACM 30(9), 1987.
- Michael D. Vose, [A Linear Algorithm for Generating Random Numbers with a Given Distribution](https://doi.org/10.1109/32.92917), IEEE Transactions on Software Engineering 17(9), 1991.
- Thomas L. Draper and Feras A. Saad, [Efficient Online Random Sampling via Randomness Recycling](https://www.cs.cmu.edu/~fsaad/assets/papers/2026-DraperEtAl-SODA.pdf), SODA 2026.
- Russ Cox and Filippo Valsorda, [Secure Randomness in Go 1.22](https://go.dev/blog/chacha8rand), and the [C2SP ChaCha8Rand specification](https://c2sp.org/chacha8rand).
- IEEE Std 802c-2017, RFCs 8948, 4291 and 9542, and the Bluetooth Core Specification device-address and `ah` sections.
- RFCs 6890, 5737, 6598, 3927, 2526, 7274, 5398, 6793, 6996, 7300, and 7607 and the IANA special-purpose registries.
- [GSMA TS.06](https://imeidb.gsma.com/imei/resources/documents/TS.06%20v26.0.pdf#page=31), [3GPP TS 23.003](https://www.etsi.org/deliver/etsi_ts/123000_123099/123003/15.11.00_60/ts_123003v151100p.pdf#page=39), [ITU-T E.118](https://www.itu.int/rec/dologin_pub.asp?id=T-REC-E.118-199607-S%21%21PDF-E&lang=e&type=items#page=6), and 3GPP2 S.R0048 for telecom formats.

## License

This project is licensed under the terms of the [MIT License](LICENSE).
