package randomizer_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand/v2"
	"runtime"
	"slices"
	"testing"

	"github.com/colduction/randomizer-go"
)

func TestN(t *testing.T) {
	testBound(t, signedOctet(127))
	testBound(t, unsignedOctet(255))
	testBound(t, int16(math.MaxInt16))
	testBound(t, uint16(math.MaxUint16))
	testBound(t, math.MaxInt)
	testBound(t, ^uint(0))
	testBound(t, int32(math.MaxInt32))
	testBound(t, uint32(math.MaxUint32))
	testBound(t, int64(math.MaxInt64))
	testBound(t, uint64(math.MaxUint64))
	testBound(t, ^uintptr(0))
	var g *randomizer.Rand
	for range 256 {
		if a, b := randomizer.IntN(17), g.IntN(17); a < 0 || a >= 17 || b < 0 || b >= 17 {
			t.Fatalf("IntN(17) = %d, %d", a, b)
		}
	}
}

func TestInteger(t *testing.T) {
	if randomizer.Int() < 0 || randomizer.Int32() < 0 || randomizer.Int64() < 0 {
		t.Fatal("negative default integer")
	}
	g := randomizer.New(rand.NewPCG(123, 456))
	ref := rand.New(rand.NewPCG(123, 456))
	for range 1024 {
		if g.Int() != ref.Int() || g.Int32() != ref.Int32() || g.Int64() != ref.Int64() ||
			g.Uint() != ref.Uint() || g.Uint32() != ref.Uint32() || g.Uint64() != ref.Uint64() {
			t.Fatal("integer stream differs from math/rand/v2")
		}
	}
	g = randomizer.New(fixedProvider(0x81234567abcdef01))
	if g.Integer[int8]() != 1 || g.Integer[uint32]() != 0xabcdef01 || g.Uint32() != 0x81234567 || g.Integer[int64]() >= 0 {
		t.Fatal("incorrect bit selection")
	}
	if got := testing.AllocsPerRun(100, func() {
		benchUint64 = randomizer.Uint64() ^ uint64(randomizer.Uint32()) ^ uint64(randomizer.Uint())
	}); got != 0 {
		t.Fatalf("unsigned draws allocated %g objects", got)
	}
}

func testBound[T randomizer.Integers](t *testing.T, n T) {
	t.Helper()
	seed := [32]byte{13}
	g := randomizer.NewSeeded(seed)
	ref := randomizer.NewSeeded(seed)
	var got, want [259]T
	for _, bound := range []T{1, 2, 3, 10, 64, n} {
		if x := randomizer.N(bound); x < 0 || x >= bound {
			t.Fatalf("N(%v) = %v", bound, x)
		}
		if x := g.N(bound); uint64(x) != ref.Range(uint64(0), uint64(bound)) {
			t.Fatalf("seeded N(%v) = %v", bound, x)
		}
		randomizer.FillN(got[:], bound)
		for _, x := range got {
			if x < 0 || x >= bound {
				t.Fatalf("FillN(%v) generated %v", bound, x)
			}
		}
		got[0], got[len(got)-1] = n, n
		g.FillN(got[1:258], bound)
		var expected [257]uint64
		ref.FillRange(expected[:], 0, uint64(bound))
		want[0], want[len(want)-1] = n, n
		for i, x := range expected {
			want[i+1] = T(x)
		}
		if got != want || g.Uint64() != ref.Uint64() {
			t.Fatalf("FillN(%T(%v)) changed stream or guard", n, bound)
		}
	}
}

func TestNInvalid(t *testing.T) {
	source := new(countingSource)
	g := randomizer.New(source)
	dst := []int{7, 8}
	for _, bound := range []int{0, -1, math.MinInt} {
		for _, draw := range []func(){
			func() { randomizer.N(bound) },
			func() { randomizer.IntN(bound) },
			func() { g.N(bound) },
			func() { g.IntN(bound) },
			func() { g.FillN(dst, bound) },
			func() { randomizer.FillN([]int(nil), bound) },
		} {
			func() {
				defer func() {
					if recover() == nil {
						t.Errorf("accepted bound %d", bound)
					}
				}()
				draw()
			}()
		}
	}
	if !slices.Equal(dst, []int{7, 8}) || source.calls != 0 {
		t.Fatal("invalid bound consumed the source or changed output")
	}
	g.FillN(dst, 1)
	g.FillN([]int(nil), 2)
	if g.IntN(1) != 0 || !slices.Equal(dst, []int{0, 0}) || source.calls != 0 {
		t.Fatal("constant or empty draw consumed randomness")
	}
}

func TestFillFloat32Reader(t *testing.T) {
	var data [16]byte
	for i, bits := range []uint32{0, 255, 256, math.MaxUint32} {
		binary.LittleEndian.PutUint32(data[i*4:], bits)
	}
	r := bytes.NewReader(data[:])
	var dst [4]float32
	randomizer.NewFromReader(r).FillFloat32(dst[:])
	for i, x := range []float32{0, 0, 0x1p-24, 1 - 0x1p-24} {
		if math.Float32bits(dst[i]) != math.Float32bits(x) {
			t.Fatalf("reader float %d = %g, want %g", i, dst[i], x)
		}
	}
	if r.Len() != 0 {
		t.Fatalf("reader has %d bytes left", r.Len())
	}
}

var (
	benchInt64  int64
	benchUint64 uint64
	benchF32    float32
	benchF64    float64
)

func TestNumericPackageFills(t *testing.T) {
	var signed [33]signedOctet
	var unsigned [33]unsignedOctet
	var floats [33]float64
	left, right := randomizer.Integer[signedOctet](), randomizer.Integer[unsignedOctet]()
	signed[0], unsigned[0] = left, right
	signed[32], unsigned[32] = 127, 255
	randomizer.Fill(signed[1:32])
	randomizer.Fill(unsigned[1:32])
	randomizer.FillRange(signed[1:32], 127, -128)
	randomizer.FillRange(unsigned[1:32], 255, 7)
	randomizer.FillFloat64(floats[:])
	if signed[0] != left || unsigned[0] != right || signed[32] != 127 || unsigned[32] != 255 {
		t.Fatal("package fill changed neighboring storage")
	}
	for i := 1; i < 32; i++ {
		if signed[i] == 127 || unsigned[i] < 7 || unsigned[i] == 255 {
			t.Fatalf("out-of-range package fill at %d: signed=%d unsigned=%d", i, signed[i], unsigned[i])
		}
		if floats[i] < 0 || floats[i] >= 1 || math.IsNaN(floats[i]) {
			t.Fatalf("package FillFloat64[%d] = %g", i, floats[i])
		}
	}
	for low := -128; low <= 127; low++ {
		for high := low + 1; high <= 127; high++ {
			if got := int(randomizer.Range(signedOctet(high), signedOctet(low))); got < low || got >= high {
				t.Fatalf("Range(%d, %d) = %d", high, low, got)
			}
		}
	}
}

func TestNumberFloatRanges(t *testing.T) {
	for range 10000 {
		f32 := randomizer.Float32()
		if !(f32 >= 0 && f32 < 1) {
			t.Fatalf("Float32 out of range [0,1): %v", f32)
		}
		f64 := randomizer.Float64()
		if !(f64 >= 0 && f64 < 1) {
			t.Fatalf("Float64 out of range [0,1): %v", f64)
		}
	}
}

func TestRangeSigned(t *testing.T) {
	min, max := int64(-1000), int64(1000)
	for range 10000 {
		v := randomizer.Range(min, max)
		if v < min || v >= max {
			t.Fatalf("Range out of range [%d,%d): %d", min, max, v)
		}
	}
}

func TestRangeSignedSwappedBounds(t *testing.T) {
	min, max := int64(1000), int64(-1000)
	for range 10000 {
		v := randomizer.Range(min, max)
		if v < max || v >= min {
			t.Fatalf("Range with swapped bounds out of range [%d,%d): %d", max, min, v)
		}
	}
}

func TestRangeSignedEqualBounds(t *testing.T) {
	if got := randomizer.Range(int64(42), int64(42)); got != 42 {
		t.Fatalf("Range equal bounds = %d, want 42", got)
	}
}

func TestRangeUnsigned(t *testing.T) {
	min, max := uint64(10), uint64(100000)
	for range 10000 {
		v := randomizer.Range(min, max)
		if v < min || v >= max {
			t.Fatalf("Range out of range [%d,%d): %d", min, max, v)
		}
	}
}

func TestRangeUnsignedSwappedBounds(t *testing.T) {
	min, max := uint64(100000), uint64(10)
	for range 10000 {
		v := randomizer.Range(min, max)
		if v < max || v >= min {
			t.Fatalf("Range with swapped bounds out of range [%d,%d): %d", max, min, v)
		}
	}
}

func TestRangeUnsignedEqualBounds(t *testing.T) {
	if got := randomizer.Range(uint64(7), uint64(7)); got != 7 {
		t.Fatalf("Range equal bounds = %d, want 7", got)
	}
}

func BenchmarkNumberInt(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		benchInt64 = randomizer.Integer[int64]()
	}
}

func BenchmarkRangeSigned(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		benchInt64 = randomizer.Range(int64(-100000), int64(100000))
	}
}

func BenchmarkNumberUint(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		benchUint64 = randomizer.Integer[uint64]()
	}
}

func BenchmarkRangeUnsigned(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		benchUint64 = randomizer.Range(uint64(100), uint64(1000000))
	}
}

func BenchmarkNumberFloat32(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		benchF32 = randomizer.Float32()
	}
}

func BenchmarkNumberFloat64(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		benchF64 = randomizer.Float64()
	}
}

func BenchmarkNumberUintParallel(b *testing.B) {
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		var sink uint64
		for pb.Next() {
			sink += randomizer.Integer[uint64]()
		}
		runtime.KeepAlive(sink)
	})
}

func BenchmarkFillRange(b *testing.B) {
	for _, source := range performanceSources[:3] {
		b.Run(source.name, func(b *testing.B) {
			g := source.new()
			for _, span := range []uint64{2, 3, 10, 256, 257, 1000, 1 << 16, 1<<20 + 1, 1 << 32, 1<<32 + 1, 1<<63 + 1, math.MaxUint64} {
				b.Run(fmt.Sprint(span), func(b *testing.B) {
					var out [257]uint64
					b.ReportAllocs()
					for b.Loop() {
						g.FillRange(out[:], 0, span)
					}
					runtime.KeepAlive(out)
				})
			}
		})
	}
}

func BenchmarkFillFloat32(b *testing.B) {
	for _, source := range performanceSources[:3] {
		b.Run(source.name, func(b *testing.B) {
			g := source.new()
			var out [257]float32
			b.ReportAllocs()
			for b.Loop() {
				g.FillFloat32(out[:])
			}
			runtime.KeepAlive(out)
		})
	}
}

func TestRandIntervalConsumption(t *testing.T) {
	source := newSeqProvider(t, math.MaxUint64)
	g := randomizer.New(source)
	if got := g.Range(int64(math.MinInt64), math.MinInt64); got != math.MinInt64 {
		t.Fatalf("constant signed interval = %d", got)
	}
	var dst [17]uint64
	g.FillRange(dst[:], math.MaxUint64, math.MaxUint64)
	for _, x := range dst {
		if x != math.MaxUint64 {
			t.Fatalf("constant unsigned interval = %d", x)
		}
	}
	if source.i != 0 {
		t.Fatalf("constant intervals consumed %d words", source.i)
	}
	if got := g.Range(uint64(math.MaxUint64), 0); got != math.MaxUint64-1 {
		t.Fatalf("reversed unsigned interval = %d", got)
	}
}
