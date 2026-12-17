package randomizer

import (
	"math/bits"
	"math/rand/v2"
	"unsafe"
)

// Integers is the constraint for all signed and unsigned integer types and their named variants.
type Integers interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr
}

const (
	inv24 float32 = 1.0 / (1 << 24)
	inv53 float64 = 1.0 / (1 << 53)
)

func boundedFrom(x, n uint64, p provider) uint64 {
	if hi, lo := bits.Mul64(x, n); lo >= n {
		return hi
	}
	return boundedSlow(x, n, p)
}

func boundedSlow(x, n uint64, p provider) uint64 {
	threshold := -n % n
	hi, lo := bits.Mul64(x, n)
	for lo < threshold {
		hi, lo = bits.Mul64(p.Uint64(), n)
	}
	return hi
}

func uniformUint64n(n uint64, p provider) uint64 {
	if n <= 1 {
		return 0
	}
	return boundedFrom(p.Uint64(), n, p)
}

// Int returns a uniform nonnegative integer.
func Int() int { return rand.Int() }

// Int32 returns a uniform nonnegative 31-bit integer.
func Int32() int32 { return rand.Int32() }

// Int64 returns a uniform nonnegative 63-bit integer.
func Int64() int64 { return rand.Int64() }

// Uint returns a uniform unsigned integer of the native word size.
func Uint() uint { return rand.Uint() }

// Uint64 returns a uniform 64-bit word from the fast package source.
func Uint64() uint64 { return rand.Uint64() }

// Uint32 returns a uniform 32-bit word from the fast package source.
func Uint32() uint32 { return rand.Uint32() }

// N returns a uniform integer in [0, n) with the same type as its bound.
// It panics if the bound is not positive.
func N[T Integers](n T) T {
	return rand.N(n)
}

// IntN returns a uniform integer in [0, n). It panics if the bound is not positive.
func IntN(n int) int { return rand.IntN(n) }

// Integer returns a uniform value over the entire range of the requested
// integer type, including negative values for signed types.
func Integer[T Integers]() T {
	return T(rand.Uint64())
}

// Range returns a uniform integer in [min, max), swapping reversed bounds.
// Equal bounds return that value without consuming randomness.
func Range[T Integers](min, max T) T {
	if min > max {
		min, max = max, min
	}
	span := uint64(max) - uint64(min)
	if span <= 1 {
		return min
	}
	return min + T(boundedFrom(rand.Uint64(), span, fastProvider{}))
}

// Float32 returns a uniformly distributed random float32 on the 24-bit grid in [0, 1).
func Float32() float32 {
	return float32(rand.Uint64()>>40) * inv24
}

// Float64 returns a uniformly distributed random float64 on the 53-bit grid in [0, 1).
func Float64() float64 {
	return float64(rand.Uint64()>>11) * inv53
}

// Int returns a uniform nonnegative integer.
func (g *Rand) Int() int { return int(uint(g.Uint64()) << 1 >> 1) }

// Int32 returns a uniform nonnegative 31-bit integer.
func (g *Rand) Int32() int32 { return int32(g.Uint32() >> 1) }

// Int64 returns a uniform nonnegative 63-bit integer.
func (g *Rand) Int64() int64 { return int64(g.Uint64() &^ (1 << 63)) }

// Uint returns a uniform unsigned integer of the native word size.
func (g *Rand) Uint() uint { return uint(g.Uint64()) }

// Integer returns a uniform value over the entire range of the requested
// integer type, including negative values for signed types. It takes the
// low bits of one [Rand.Uint64] word even for narrower types.
func (g *Rand) Integer[T Integers]() T { return T(g.Uint64()) }

// N returns a uniform integer in [0, n) with the same type as its bound.
// It panics if the bound is not positive. A bound of one consumes no randomness.
func (g *Rand) N[T Integers](n T) T {
	if n <= 0 {
		panic("randomizer: invalid argument to N")
	}
	return T(g.bounded(uint64(n)))
}

// IntN returns a uniform integer in [0, n). It panics if the bound is not positive.
// A bound of one consumes no randomness.
func (g *Rand) IntN(n int) int { return g.N(n) }

// Range returns a uniform integer in [min, max), swapping reversed bounds.
// Equal bounds return that value without consuming randomness.
func (g *Rand) Range[T Integers](min, max T) T {
	if min > max {
		min, max = max, min
	}
	return min + T(g.bounded(uint64(max)-uint64(min)))
}

func (g *Rand) bounded(span uint64) uint64 {
	if span <= 1 {
		return 0
	}
	if g == nil || g.provider == nil {
		return boundedFrom(rand.Uint64(), span, fastProvider{})
	}
	s := openSharedProvider(g.provider)
	defer s.close()
	return boundedFrom(s.Uint64(), span, s.provider)
}

// Float32 returns a value on the uniform 24-bit grid in [0, 1).
func (g *Rand) Float32() float32 {
	return float32(g.Uint32()>>8) * inv24
}

// Float64 returns a value on the uniform 53-bit grid in [0, 1).
func (g *Rand) Float64() float64 {
	return float64(g.Uint64()>>11) * inv53
}

// FillN fills caller-owned storage with independent uniform integers in [0, n).
// It panics if the bound is not positive, even for an empty destination.
func FillN[T Integers](dst []T, n T) { (*Rand)(nil).FillN(dst, n) }

// Fill fills caller-owned storage with independent integers over the full type range.
func Fill[T Integers](dst []T) { (*Rand)(nil).Fill(dst) }

// FillRange fills caller-owned storage with uniform integers in [min, max).
// Reversed bounds are swapped. Equal bounds fill a constant without randomness.
func FillRange[T Integers](dst []T, min, max T) {
	(*Rand)(nil).FillRange(dst, min, max)
}

// FillFloat32 fills caller-owned storage with values on the uniform 24-bit grid in [0, 1).
func FillFloat32(dst []float32) { (*Rand)(nil).FillFloat32(dst) }

// FillFloat64 fills caller-owned storage with values on the uniform 53-bit grid in [0, 1).
func FillFloat64(dst []float64) { (*Rand)(nil).FillFloat64(dst) }

// FillN fills caller-owned storage with independent uniform integers in [0, n).
// It panics before writing if the bound is not positive, even for an empty
// destination. A bound of one and empty destinations consume no randomness.
func (g *Rand) FillN[T Integers](dst []T, n T) {
	if n <= 0 {
		panic("randomizer: invalid argument to FillN")
	}
	fillBounded(dst, 0, uint64(n), g.source())
}

// Fill fills caller-owned storage with independent integers over the full type range.
// Narrow values use successive low bits of each word. A short tail discards
// unused bits. The secure source reads only the required number of bytes.
func (g *Rand) Fill[T Integers](dst []T) {
	s := openSharedProvider(g.source())
	defer s.close()
	fillIntegers(dst, s.provider)
}

// FillRange fills caller-owned storage with uniform integers in [min, max).
// Reversed bounds are swapped. Equal bounds and empty destinations consume no randomness.
// A source failure panics and may leave partial output.
//
// Integer batches use Lemire (2019), Algorithm 5, and Brackett-Rozinsky
// and Lemire (2025), Theorem 1 and Algorithm 2. A batch is accepted only
// when the low word of the product reaches the joint rejection threshold.
func (g *Rand) FillRange[T Integers](dst []T, min, max T) {
	if min > max {
		min, max = max, min
	}
	fillBounded(dst, uint64(min), uint64(max)-uint64(min), g.source())
}

// FillFloat32 fills caller-owned storage with values on the uniform 24-bit grid in [0, 1).
func (g *Rand) FillFloat32(dst []float32) {
	s := openSharedProvider(g.source())
	defer s.close()
	if _, ok := s.provider.(cryptoProvider); ok {
		fillSecureFloats(dst)
		return
	}
	if _, ok := s.provider.(fastProvider); ok {
		for len(dst) >= 2 {
			x := rand.Uint64()
			dst[0] = float32(x>>40) * inv24
			dst[1] = float32(uint32(x)>>8) * inv24
			dst = dst[2:]
		}
		if len(dst) != 0 {
			dst[0] = Float32()
		}
		return
	}
	if stream, ok := s.provider.(*uint64Stream); ok {
		for i := range dst {
			dst[i] = float32(stream.source.Uint64()>>40) * inv24
		}
		return
	}
	for i := range dst {
		dst[i] = float32(s.Uint32()>>8) * inv24
	}
}

// FillFloat64 fills caller-owned storage with values on the uniform 53-bit grid in [0, 1).
func (g *Rand) FillFloat64(dst []float64) {
	s := openSharedProvider(g.source())
	defer s.close()
	if _, ok := s.provider.(cryptoProvider); ok {
		fillSecureFloats(dst)
		return
	}
	if _, ok := s.provider.(fastProvider); ok {
		for i := range dst {
			dst[i] = float64(rand.Uint64()>>11) * inv53
		}
		return
	}
	source := wordSource(s.provider)
	for i := range dst {
		dst[i] = float64(source.Uint64()>>11) * inv53
	}
}

func wordSource(p provider) rand.Source {
	if stream, ok := p.(*uint64Stream); ok {
		return stream.source
	}
	return p
}

func fillIntegers[T Integers](dst []T, p provider) {
	if _, ok := p.(cryptoProvider); ok {
		fillSecureIntegers(dst)
		return
	}
	if out, ok := any(dst).([]byte); ok {
		fillRandomBytes(out, wordSource(p))
		return
	}
	var value T
	width := uint(unsafe.Sizeof(value) * 8)
	source := wordSource(p)
	if width < 64 {
		_, fast := p.(fastProvider)
		count := int(64 / width)
		for len(dst) >= count {
			var x uint64
			if fast {
				x = rand.Uint64()
			} else {
				x = source.Uint64()
			}
			dst[0], dst[1] = T(x), T(x>>width)
			if width <= 16 {
				dst[2], dst[3] = T(x>>(2*width)), T(x>>(3*width))
			}
			if width == 8 {
				dst[4], dst[5], dst[6], dst[7] = T(x>>32), T(x>>40), T(x>>48), T(x>>56)
			}
			dst = dst[count:]
		}
		if len(dst) != 0 {
			x := source.Uint64()
			for i := range dst {
				dst[i] = T(x)
				x >>= width
			}
		}
		return
	}
	if _, ok := p.(fastProvider); ok {
		for i := range dst {
			dst[i] = T(rand.Uint64())
		}
		return
	}
	for i := range dst {
		dst[i] = T(source.Uint64())
	}
}

func fillBounded[T Integers](dst []T, base, span uint64, input provider) {
	if span <= 1 {
		for i := range dst {
			dst[i] = T(base)
		}
		return
	}
	if len(dst) == 0 {
		return
	}
	session := openProvider(input)
	defer session.close()
	p := session.provider
	_, fast := p.(fastProvider)
	secure := secureWordBuffer(p)
	source := wordSource(p)
	if span&(span-1) == 0 {
		width := bits.TrailingZeros64(span)
		count := 64 / width
		for len(dst) > 0 {
			var x uint64
			if fast {
				x = rand.Uint64()
			} else if secure != nil {
				if secure.unread == 0 {
					secure.refill(len(dst), count)
				}
				x = secure.take()
			} else {
				x = source.Uint64()
			}
			take := min(count, len(dst))
			batch := dst[:take]
			for len(batch) >= 4 {
				batch[0] = T(base + (x & (span - 1)))
				x >>= uint(width)
				batch[1] = T(base + (x & (span - 1)))
				x >>= uint(width)
				batch[2] = T(base + (x & (span - 1)))
				x >>= uint(width)
				batch[3] = T(base + (x & (span - 1)))
				x >>= uint(width)
				batch = batch[4:]
			}
			for i := range batch {
				batch[i] = T(base + (x & (span - 1)))
				x >>= uint(width)
			}
			dst = dst[take:]
		}
		return
	}
	if span >= 1<<32 {
		threshold := -span % span
		_, seeded := source.(*rand.ChaCha8)
		if !fast && !seeded && secure == nil {
			for i := range dst {
				hi, lo := bits.Mul64(source.Uint64(), span)
				for lo < threshold {
					hi, lo = bits.Mul64(source.Uint64(), span)
				}
				dst[i] = T(base + hi)
			}
			return
		}
		for i := 0; i < len(dst); {
			var x uint64
			if fast {
				x = rand.Uint64()
			} else if secure != nil {
				if secure.unread == 0 {
					secure.refill(len(dst)-i, 1)
				}
				x = secure.take()
			} else {
				x = source.Uint64()
			}
			hi, lo := bits.Mul64(x, span)
			dst[i] = T(base + hi)
			_, rejected := bits.Sub64(lo, threshold, 0)
			i += 1 - int(rejected)
		}
		return
	}
	spec := intervalBatch(span)
	count := int(spec.k)
	for len(dst) > 0 {
		n := min(len(dst), count)
		var x uint64
		if fast {
			x = rand.Uint64()
		} else if secure != nil {
			x = secure.nextBatch(len(dst), count)
		} else {
			x = source.Uint64()
		}
		batch := dst[:n]
		for len(batch) >= 3 {
			first, low := bits.Mul64(x, span)
			second, low := bits.Mul64(low, span)
			third, low := bits.Mul64(low, span)
			batch[0], batch[1], batch[2] = T(base+first), T(base+second), T(base+third)
			x = low
			batch = batch[3:]
		}
		for i := range batch {
			var hi uint64
			hi, x = bits.Mul64(x, span)
			batch[i] = T(base + hi)
		}
		if spec.accept(x, span, n) {
			dst = dst[n:]
		}
	}
}

func intervalBatch(span uint64) batchSpec {
	if span < uint64(len(batchSpecs)) {
		return batchSpecs[span]
	}
	return newBatchSpec(span)
}
