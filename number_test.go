package randomizer_test

import (
	"fmt"
	"math"
	"runtime"
	"testing"

	"github.com/colduction/randomizer-go"
)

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
	left, right := randomizer.Int[signedOctet](), randomizer.Uint[unsignedOctet]()
	signed[0], unsigned[0] = left, right
	signed[32], unsigned[32] = 127, 255
	randomizer.FillInt(signed[1:32])
	randomizer.FillUint(unsigned[1:32])
	randomizer.FillIntInterval(signed[1:32], 127, -128)
	randomizer.FillUintInterval(unsigned[1:32], 255, 7)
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
			if got := int(randomizer.IntInterval(signedOctet(high), signedOctet(low))); got < low || got >= high {
				t.Fatalf("IntInterval(%d, %d) = %d", high, low, got)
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

func TestNumberIntIntervalRange(t *testing.T) {
	min, max := int64(-1000), int64(1000)
	for range 10000 {
		v := randomizer.IntInterval(min, max)
		if v < min || v >= max {
			t.Fatalf("IntInterval out of range [%d,%d): %d", min, max, v)
		}
	}
}

func TestNumberIntIntervalSwappedBounds(t *testing.T) {
	min, max := int64(1000), int64(-1000)
	for range 10000 {
		v := randomizer.IntInterval(min, max)
		if v < max || v >= min {
			t.Fatalf("IntInterval with swapped bounds out of range [%d,%d): %d", max, min, v)
		}
	}
}

func TestNumberIntIntervalEqualBounds(t *testing.T) {
	if got := randomizer.IntInterval(int64(42), int64(42)); got != 42 {
		t.Fatalf("IntInterval equal bounds = %d, want 42", got)
	}
}

func TestNumberUintIntervalRange(t *testing.T) {
	min, max := uint64(10), uint64(100000)
	for range 10000 {
		v := randomizer.UintInterval(min, max)
		if v < min || v >= max {
			t.Fatalf("UintInterval out of range [%d,%d): %d", min, max, v)
		}
	}
}

func TestNumberUintIntervalSwappedBounds(t *testing.T) {
	min, max := uint64(100000), uint64(10)
	for range 10000 {
		v := randomizer.UintInterval(min, max)
		if v < max || v >= min {
			t.Fatalf("UintInterval with swapped bounds out of range [%d,%d): %d", max, min, v)
		}
	}
}

func TestNumberUintIntervalEqualBounds(t *testing.T) {
	if got := randomizer.UintInterval(uint64(7), uint64(7)); got != 7 {
		t.Fatalf("UintInterval equal bounds = %d, want 7", got)
	}
}

func BenchmarkNumberInt(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		benchInt64 = randomizer.Int[int64]()
	}
}

func BenchmarkNumberIntInterval(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		benchInt64 = randomizer.IntInterval(int64(-100000), int64(100000))
	}
}

func BenchmarkNumberUint(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		benchUint64 = randomizer.Uint[uint64]()
	}
}

func BenchmarkNumberUintInterval(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		benchUint64 = randomizer.UintInterval(uint64(100), uint64(1000000))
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
			sink += randomizer.Uint[uint64]()
		}
		runtime.KeepAlive(sink)
	})
}

func BenchmarkFillUintInterval(b *testing.B) {
	for _, source := range performanceSources[:3] {
		b.Run(source.name, func(b *testing.B) {
			g := source.new()
			for _, span := range []uint64{2, 256, 257, 1<<32 + 1, 1<<63 + 1, math.MaxUint64} {
				b.Run(fmt.Sprint(span), func(b *testing.B) {
					var out [257]uint64
					b.ReportAllocs()
					for b.Loop() {
						g.FillUintInterval(out[:], 0, span)
					}
					runtime.KeepAlive(out)
				})
			}
		})
	}
}

func TestGeneratorIntervalConsumption(t *testing.T) {
	source := newSeqProvider(t, math.MaxUint64)
	g := randomizer.FromSource(source)
	if got := g.IntInterval(int64(math.MinInt64), math.MinInt64); got != math.MinInt64 {
		t.Fatalf("constant signed interval = %d", got)
	}
	var dst [17]uint64
	g.FillUintInterval(dst[:], math.MaxUint64, math.MaxUint64)
	for _, x := range dst {
		if x != math.MaxUint64 {
			t.Fatalf("constant unsigned interval = %d", x)
		}
	}
	if source.i != 0 {
		t.Fatalf("constant intervals consumed %d words", source.i)
	}
	if got := g.UintInterval(uint64(math.MaxUint64), 0); got != math.MaxUint64-1 {
		t.Fatalf("reversed unsigned interval = %d", got)
	}
}
