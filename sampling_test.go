package randomizer

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"math/rand/v2"
	"runtime"
	"slices"
	"sync"
	"testing"
)

type samplingScript struct {
	words []uint64
	next  int
}

func TestPerm(t *testing.T) {
	for _, n := range []int{0, 1, 2, 3, 4, 17, 256, 1<<15 + 1} {
		seed := [32]byte{1}
		want := make([]int, n)
		if err := NewSeeded(seed).SampleIndices(want, n); err != nil {
			t.Fatal(err)
		}
		if got := NewSeeded(seed).Perm(n); got == nil || !slices.Equal(got, want) {
			t.Fatalf("seeded permutation differs at n=%d", n)
		}
		got := Perm(n)
		if got == nil || len(got) != n {
			t.Fatalf("invalid result for n=%d", n)
		}
		slices.Sort(got)
		for i, v := range got {
			if i != v {
				t.Fatalf("n=%d sorted index %d contains %d", n, i, v)
			}
		}
	}
	g := New(new(samplingScript))
	if got := g.Perm(1); !slices.Equal(got, []int{0}) {
		t.Fatal(got)
	}
	defer func() {
		if recover() == nil {
			t.Error("negative size did not panic")
		}
	}()
	g.Perm(-1)
}

func TestShuffleCallback(t *testing.T) {
	g := NewSeeded([32]byte{123})
	for _, shuffle := range []func(int, func(int, int)){Shuffle, g.Shuffle} {
		shuffle(0, nil)
		shuffle(1, nil)
		a := []int{1, 2, 3, 4, 5}
		b := []int{-1, -2, -3, -4, -5}
		var swaps int
		shuffle(len(a), func(i, j int) {
			_ = g.Uint64()
			a[i], a[j] = a[j], a[i]
			b[i], b[j] = b[j], b[i]
			swaps++
		})
		if swaps != len(a)-1 {
			t.Fatalf("got %d swaps", swaps)
		}
		for i := range a {
			if a[i] != -b[i] {
				t.Fatal("parallel slices lost alignment")
			}
		}
		slices.Sort(a)
		if !slices.Equal(a, []int{1, 2, 3, 4, 5}) {
			t.Fatal(a)
		}
		func() {
			defer func() {
				if recover() == nil {
					t.Fatal("negative shuffle size did not panic")
				}
			}()
			shuffle(-1, nil)
		}()
	}
}

func (s *samplingScript) Read(dst []byte) (int, error) {
	fillRandomBytes(dst, s)
	return len(dst), nil
}

func (s *samplingScript) Uint32() uint32 {
	return uint32(s.Uint64() >> 32)
}

func (s *samplingScript) Uint64() uint64 {
	if s.next == len(s.words) {
		panic("unexpected random draw")
	}
	word := s.words[s.next]
	s.next++
	return word
}

func wordForChoice(choice, bound uint64) uint64 {
	word, _ := bits.Div64(choice, 0, bound)
	return word + 2
}

func forEachSamplingPath(bounds []uint64, visit func([]uint64)) {
	words := make([]uint64, len(bounds))
	var walk func(int)
	walk = func(i int) {
		if i == len(bounds) {
			visit(words)
			return
		}
		for choice := range bounds[i] {
			words[i] = wordForChoice(choice, bounds[i])
			walk(i + 1)
		}
	}
	walk(0)
}

func validSample(values []int, population int) bool {
	for i, value := range values {
		if value < 0 || value >= population {
			return false
		}
		if slices.Contains(values[:i], value) {
			return false
		}
	}
	return true
}

func TestShuffleExhaustive(t *testing.T) {
	for n := 0; n <= 6; n++ {
		var bounds []uint64
		for bound := n; bound > 1; bound-- {
			bounds = append(bounds, uint64(bound))
		}
		counts := make(map[string]int)
		forEachSamplingPath(bounds, func(words []uint64) {
			values := make([]int, n)
			for i := range values {
				values[i] = i
			}
			g := newRand(&samplingScript{words: words})
			g.ShuffleSlice(values)
			if !validSample(values, n) {
				t.Fatalf("shuffle of %d produced %v", n, values)
			}
			counts[fmt.Sprint(values)]++
		})
		want := 1
		for i := 2; i <= n; i++ {
			want *= i
		}
		if len(counts) != want {
			t.Fatalf("shuffle of %d produced %d permutations, want %d", n, len(counts), want)
		}
		for output, count := range counts {
			if count != 1 {
				t.Fatalf("shuffle of %d produced %s %d times", n, output, count)
			}
		}
	}
}

func TestShuffleBatchedExhaustive(t *testing.T) {
	for n := 2; n <= 8; n++ {
		var bounds []uint64
		for remaining := n; remaining > 1; {
			bound := uint64(remaining)
			if remaining >= 4 {
				bound *= uint64((remaining - 1) * (remaining - 2) * (remaining - 3))
				remaining -= 4
			} else {
				remaining--
			}
			bounds = append(bounds, bound)
		}
		seen := make(map[[8]byte]bool)
		forEachSamplingPath(bounds, func(words []uint64) {
			var values [8]byte
			for i := range n {
				values[i] = byte(i)
			}
			source := &samplingScript{words: words}
			New(source).ShuffleSlice(values[:n])
			if seen[values] || source.next != len(words) {
				t.Fatalf("length %d: duplicate permutation or wrong word count for %v", n, values)
			}
			seen[values] = true
		})
		want := 1
		for i := 2; i <= n; i++ {
			want *= i
		}
		if len(seen) != want {
			t.Fatalf("length %d: %d permutations, want %d", n, len(seen), want)
		}
	}
}

func TestShuffleBatchBoundaries(t *testing.T) {
	for _, n := range []int{4, 5, 6, 7, 127, 128, 129, 130, 131, 32767, 32768, 32769, 32770} {
		values := make([]int, n)
		words := make([]uint64, n+1)
		for i := range values {
			values[i] = i
			words[i+1] = ^uint64(0)
		}
		source := &samplingScript{words: words}
		New(source).ShuffleSlice(values)
		if source.next < 2 || !slices.IsSorted(values) {
			t.Fatalf("length %d: rejected batch changed order", n)
		}
		secure := NewSecure()
		if got := testing.AllocsPerRun(3, func() { secure.ShuffleSlice(values) }); got != 0 {
			t.Fatalf("length %d: %v allocations", n, got)
		}
		slices.Sort(values)
		for i, v := range values {
			if i != v {
				t.Fatalf("length %d: sorted[%d]=%d", n, i, v)
			}
		}
	}
}

func TestShuffleLargeBoundFailure(t *testing.T) {
	source := &samplingScript{words: []uint64{math.MaxUint64}}
	g := New(source)
	func() {
		defer func() {
			if got := recover(); got != "unexpected random draw" || source.next != 1 {
				t.Fatalf("panic = %v after %d draws", got, source.next)
			}
		}()
		g.ShuffleSlice(make([]struct{}, 1<<30+1))
	}()
	source.words = append(source.words, 17)
	if got := g.Integer[uint64](); got != 17 {
		t.Fatalf("word after failure = %d", got)
	}
}

func TestSampleDensePoolBoundaries(t *testing.T) {
	for _, n := range []int{1023, 1024, 1025, 65535, 65536, 65537} {
		dst := make([]int, n/2+1)
		g := NewSeeded([32]byte{19})
		if err := g.SampleIndices(dst, n); err != nil {
			t.Fatal(err)
		}
		seen := make([]bool, n)
		for _, v := range dst {
			if v < 0 || v >= n || seen[v] {
				t.Fatalf("population %d: duplicate or invalid value %d", n, v)
			}
			seen[v] = true
		}
		for i := range dst {
			dst[i] = 0
		}
		sampleDense(dst, n)
		if dst[1] != n-1 {
			t.Fatalf("population %d: maximum index %d", n, dst[1])
		}
	}
}

func TestSampleIndicesExhaustive(t *testing.T) {
	for population := 0; population <= 6; population++ {
		for k := 0; k <= population; k++ {
			var bounds []uint64
			if k == population {
				for bound := population; bound > 1; bound-- {
					bounds = append(bounds, uint64(bound))
				}
			} else {
				for i := range k {
					bounds = append(bounds, uint64(population-k+i+1))
				}
			}
			counts := make(map[string]int)
			forEachSamplingPath(bounds, func(words []uint64) {
				dst := make([]int, k)
				g := newRand(&samplingScript{words: words})
				if err := g.SampleIndices(dst, population); err != nil {
					t.Fatal(err)
				}
				if !validSample(dst, population) {
					t.Fatalf("sample %d of %d produced %v", k, population, dst)
				}
				counts[fmt.Sprint(dst)]++
			})
			want := 1
			for i := range k {
				want *= population - i
			}
			if len(counts) != want {
				t.Fatalf("sample %d of %d produced %d ordered samples, want %d", k, population, len(counts), want)
			}
			for output, count := range counts {
				if count != 1 {
					t.Fatalf("sample %d of %d produced %s %d times", k, population, output, count)
				}
			}
		}
	}
}

func TestSampleSparseExhaustive(t *testing.T) {
	for population := 1; population <= 6; population++ {
		for k := 1; k <= population; k++ {
			bounds := make([]uint64, k)
			for i := range bounds {
				bounds[i] = uint64(population - i)
			}
			counts := make(map[string]int)
			forEachSamplingPath(bounds, func(words []uint64) {
				dst := make([]int, k)
				for i, x := range words {
					choice, _ := bits.Mul64(x, uint64(population-i))
					dst[i] = int(choice)
				}
				dense := slices.Clone(dst)
				native := slices.Clone(dst)
				small := slices.Clone(dst)
				sampleSparse(dst, population)
				sampleDense(dense, population)
				samplePool(native, make([]int, population))
				sampleSmallSparse(small, population)
				if !slices.Equal(dst, dense) || !slices.Equal(dst, native) || !slices.Equal(dst, small) {
					t.Fatalf("dense %v, native %v, stack %v and sparse %v differ", dense, native, small, dst)
				}
				if !validSample(dst, population) {
					t.Fatalf("sparse sample %d of %d produced %v", k, population, dst)
				}
				counts[fmt.Sprint(dst)]++
			})
			want := 1
			for i := range k {
				want *= population - i
			}
			if len(counts) != want {
				t.Fatalf("sparse sample %d of %d produced %d ordered samples, want %d", k, population, len(counts), want)
			}
			for output, count := range counts {
				if count != 1 {
					t.Fatalf("sparse sample %d of %d produced %s %d times", k, population, output, count)
				}
			}
		}
	}
}

func TestSampleFloydBatched(t *testing.T) {
	for population := 2; population <= 7; population++ {
		for k := 1; k < population; k++ {
			var bounds []uint64
			want := 1
			for i := 0; i < k; {
				bound := population - i
				switch {
				case i+4 <= k:
					bound *= (bound - 1) * (bound - 2) * (bound - 3)
					i += 4
				case i+2 <= k:
					bound *= bound - 1
					i += 2
				default:
					i++
				}
				bounds = append(bounds, uint64(bound))
				want *= bound
			}
			seen := make(map[string]bool)
			forEachSamplingPath(bounds, func(words []uint64) {
				dst := make([]int, k)
				sampleFloydBatched(dst, population, &samplingScript{words: words})
				if !validSample(dst, population) {
					t.Fatalf("invalid sample %v from %d", dst, population)
				}
				seen[fmt.Sprint(dst)] = true
			})
			if len(seen) != want {
				t.Fatalf("got %d ordered samples of %d from %d, want %d", len(seen), k, population, want)
			}
		}
	}
}

func TestSampleSparseCollisions(t *testing.T) {
	for _, count := range []int{64, 256, 257} {
		for _, step := range []int{0, 2048} {
			choices := make([]int, count)
			for i := range choices {
				choices[i] = 2047 + (i/2)*step
			}
			want := slices.Clone(choices)
			sampleSparse(want, math.MaxInt)
			sampleSmallSparse(choices, math.MaxInt)
			if !slices.Equal(choices, want) || !validSample(choices, math.MaxInt) {
				t.Fatalf("length %d step %d: compact sample %v, want %v", count, step, choices, want)
			}
		}
	}
}

func TestSampleIndicesStorageBoundaries(t *testing.T) {
	for _, count := range []int{17, 255, 256, 257, 65535, 65536} {
		for _, population := range []int{4*count - 1, 4 * count, 4*count + 1, 1_000_000} {
			g := NewSeeded([32]byte{7})
			dst := make([]int, count)
			if err := g.SampleIndices(dst, population); err != nil {
				t.Fatal(err)
			}
			want := make([]int, count)
			sampleChoices(want, population, &uint64Stream{source: rand.NewChaCha8([32]byte{7})})
			pool := make([]int, population)
			for i := range pool {
				pool[i] = i
			}
			for i, j := range want {
				if dst[i] != pool[j] {
					t.Fatalf("draw %d of %d from %d: got %d, want %d", i, count, population, dst[i], pool[j])
				}
				pool[j] = pool[population-1-i]
			}
		}
	}
}

func TestSampleIndicesRejectedBatch(t *testing.T) {
	for count := 17; count <= 20; count++ {
		for _, population := range []int{32767, 32768, 32769} {
			draws := (count + 1) / 2
			if population <= 1<<15 {
				draws = count/4 + (count%4+1)/2
			}
			source := &samplingScript{words: make([]uint64, draws+1)}
			for i := 1; i < len(source.words); i++ {
				source.words[i] = math.MaxUint64
			}
			dst := make([]int, count)
			if err := New(source).SampleIndices(dst, population); err != nil {
				t.Fatal(err)
			}
			if source.next != len(source.words) {
				t.Fatalf("length %d population %d: got %d draws, want %d", count, population, source.next, len(source.words))
			}
			for i, v := range dst {
				if v != population-i-1 {
					t.Fatalf("length %d population %d: rejected choice changed draw %d to %d", count, population, i, v)
				}
			}
		}
	}
}

func TestSampleChoices(t *testing.T) {
	for _, count := range []int{8, 17, 18, 19, 64, 65, 257, 512} {
		dst := make([]int, count)
		if err := NewSecure().SampleIndices(dst, 1024); err != nil || !validSample(dst, 1024) {
			t.Fatalf("secure count %d: %v, err %v", count, dst, err)
		}
	}
	for _, population := range []int{1<<30 - 1, 1 << 30, 1<<30 + 1, math.MaxInt} {
		words := make([]uint64, 66)
		for i := 1; i < len(words); i++ {
			words[i] = math.MaxUint64
		}
		source := &samplingScript{words: words}
		dst := make([]int, 65)
		if err := New(source).SampleIndices(dst, population); err != nil {
			t.Fatal(err)
		}
		for i, v := range dst {
			if v != population-i-1 {
				t.Fatalf("index %d: got %d from %d", i, v, population)
			}
		}
	}
	for _, count := range []int{2, 17, 64, 65, 257} {
		data := bytes.NewReader(bytes.Repeat([]byte{0xff}, 8*count))
		dst := make([]int, count)
		if err := NewFromReader(data).SampleIndices(dst, 1000); err != nil || data.Len() != 0 || !validSample(dst, 1000) {
			t.Fatalf("reader count %d: %v, %d bytes left, err %v", count, dst, data.Len(), err)
		}
		if err := NewSecure().SampleIndices(dst, math.MaxInt); err != nil || !validSample(dst, math.MaxInt) {
			t.Fatalf("secure count %d: %v, err %v", count, dst, err)
		}
	}
}

func TestSampleIndicesShortReader(t *testing.T) {
	var dst [17]int
	data := bytes.NewReader(bytes.Repeat([]byte{0xff}, 8*len(dst)-1))
	g := NewFromReader(data)
	func() {
		defer func() {
			if got := recover(); got != io.ErrUnexpectedEOF {
				t.Fatalf("short reader panic = %v", got)
			}
		}()
		if err := g.SampleIndices(dst[:], 1025); err != nil {
			t.Fatal(err)
		}
	}()
	data.Reset(bytes.Repeat([]byte{0xff}, 8*len(dst)))
	if err := g.SampleIndices(dst[:], 1025); err != nil || data.Len() != 0 || !validSample(dst[:], 1025) {
		t.Fatalf("after panic: %v, %d bytes left, err %v", dst, data.Len(), err)
	}
}

func TestShuffleFiniteReader(t *testing.T) {
	data := bytes.NewReader(bytes.Repeat([]byte{0xff}, 16))
	values := []int{1, 2, 3}
	NewFromReader(data).ShuffleSlice(values)
	if !slices.IsSorted(values) || data.Len() != 0 {
		t.Fatalf("shuffle %v, %d bytes left", values, data.Len())
	}
}

func TestSampleIndicesValidation(t *testing.T) {
	g := newRand(&samplingScript{})
	for _, tc := range []struct {
		population int
		values     []int
	}{
		{-1, nil},
		{-1, []int{9}},
		{0, []int{9}},
		{1, []int{9, 8}},
	} {
		before := slices.Clone(tc.values)
		if err := g.SampleIndices(tc.values, tc.population); !errors.Is(err, ErrInvalidSample) {
			t.Fatalf("sample length %d of %d error = %v", len(tc.values), tc.population, err)
		}
		if !slices.Equal(tc.values, before) {
			t.Fatalf("invalid sample changed %v to %v", before, tc.values)
		}
	}
	if err := g.SampleIndices(nil, 0); err != nil {
		t.Fatal(err)
	}
	if err := g.SampleIndices(nil, int(^uint(0)>>1)); err != nil {
		t.Fatal(err)
	}
	values := []int{9}
	if err := g.SampleIndices(values, 1); err != nil || values[0] != 0 {
		t.Fatalf("singleton sample = %v, %v", values, err)
	}
	g.ShuffleSlice([]int{1})
	g.ShuffleSlice([]int(nil))
}

func TestSampleIndicesBoundaries(t *testing.T) {
	g := NewSeeded([32]byte{42})
	const boundary = 1 << (bits.UintSize / 2)
	for _, tc := range []struct {
		population int
		count      int
	}{
		{17, 16},
		{18, 17},
		{128, 127},
		{128, 128},
		{boundary - 1, 257},
		{boundary, 257},
		{boundary + 1, 257},
		{int(^uint(0) >> 1), 8},
		{int(^uint(0) >> 1), 17},
	} {
		values := make([]int, tc.count)
		if err := g.SampleIndices(values, tc.population); err != nil {
			t.Fatal(err)
		}
		if !validSample(values, tc.population) {
			t.Fatalf("sample %d of %d produced %v", tc.count, tc.population, values)
		}
	}
	values := make([]int, 17)
	if err := SampleIndices(values, 100); err != nil || !validSample(values, 100) {
		t.Fatalf("default sample = %v, %v", values, err)
	}
	ShuffleSlice(values)
	if !validSample(values, 100) {
		t.Fatalf("default shuffle = %v", values)
	}
}

func TestSamplingReproducible(t *testing.T) {
	first := NewSeeded([32]byte{1, 2, 3})
	second := NewSeeded([32]byte{1, 2, 3})
	for _, count := range []int{1, 8, 17, 64} {
		a := make([]int, count)
		b := make([]int, count)
		if err := first.SampleIndices(a, 64); err != nil {
			t.Fatal(err)
		}
		if err := second.SampleIndices(b, 64); err != nil {
			t.Fatal(err)
		}
		first.ShuffleSlice(a)
		second.ShuffleSlice(b)
		if !slices.Equal(a, b) {
			t.Fatalf("matching seeded calls produced %v and %v", a, b)
		}
	}
}

func TestSamplingSharedGenerator(t *testing.T) {
	g := NewSeeded([32]byte{7})
	var workers sync.WaitGroup
	for range 8 {
		workers.Go(func() {
			var values [17]int
			for range 128 {
				if err := g.SampleIndices(values[:], 64); err != nil {
					t.Error(err)
					return
				}
				g.ShuffleSlice(values[:])
				if !validSample(values[:], 64) {
					t.Errorf("concurrent sample = %v", values)
					return
				}
			}
		})
	}
	workers.Wait()
}

func TestSamplingSourceFailure(t *testing.T) {
	source := &samplingScript{words: []uint64{wordForChoice(0, 3)}}
	g := newRand(source)
	values := []int{-1, -1}
	defer func() {
		if recover() == nil {
			t.Error("exhausted source did not panic")
		}
		if values[0] != 0 || values[1] != -1 {
			t.Errorf("partially filled destination = %v", values)
		}
	}()
	_ = g.SampleIndices(values, 4)
}

func TestSamplingForcedRejection(t *testing.T) {
	source := &samplingScript{words: []uint64{0, wordForChoice(1, 3), wordForChoice(0, 2)}}
	values := []int{0, 1, 2}
	newRand(source).ShuffleSlice(values)
	if !slices.Equal(values, []int{2, 0, 1}) || source.next != 3 {
		t.Fatalf("shuffle rejection gives %v after %d draws", values, source.next)
	}
	source = &samplingScript{words: []uint64{0, wordForChoice(0, 3), wordForChoice(0, 4)}}
	values = []int{-1, -1}
	if err := newRand(source).SampleIndices(values, 4); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(values, []int{3, 0}) || source.next != 3 {
		t.Fatalf("sample rejection/collision gives %v after %d draws", values, source.next)
	}
}

func TestSamplingAllocs(t *testing.T) {
	var values [256]int
	for _, count := range []int{0, 8, 16, 17, 64, 256} {
		if got := testing.AllocsPerRun(100, func() {
			if err := SampleIndices(values[:count], 256); err != nil {
				panic(err)
			}
		}); got != 0 {
			t.Fatalf("sample length %d allocates %v times", count, got)
		}
	}
	if got := testing.AllocsPerRun(100, func() {
		if err := SampleIndices(values[:], math.MaxInt); err != nil {
			panic(err)
		}
	}); got != 0 {
		t.Fatalf("sparse sample allocates %v times", got)
	}
	var dense [512]int
	if got := testing.AllocsPerRun(100, func() {
		if err := SampleIndices(dense[:], 1024); err != nil {
			panic(err)
		}
	}); got != 0 {
		t.Fatalf("dense sample allocates %v times", got)
	}
	if got := testing.AllocsPerRun(100, func() { ShuffleSlice(values[:]) }); got != 0 {
		t.Fatalf("shuffle allocates %v times", got)
	}
}

func FuzzSampleIndices(f *testing.F) {
	f.Add([]byte{1, 2, 3}, 64)
	f.Add(make([]byte, 17), 128)
	f.Add([]byte{9}, -1)
	f.Add(make([]byte, 257), 1_000_000)
	f.Fuzz(func(t *testing.T, data []byte, population int) {
		if len(data) > 512 {
			return
		}
		population %= 1_000_001
		dst := make([]int, len(data))
		for i := range dst {
			dst[i] = -1
		}
		g := New(rand.NewPCG(uint64(len(data)), uint64(population)))
		err := g.SampleIndices(dst, population)
		if population < 0 || len(dst) > population {
			if !errors.Is(err, ErrInvalidSample) {
				t.Fatalf("invalid input error = %v", err)
			}
			for _, value := range dst {
				if value != -1 {
					t.Fatal("invalid sample changed destination")
				}
			}
		} else if err != nil || !validSample(dst, population) {
			t.Fatalf("sample = %v, error = %v", dst, err)
		}
	})
}

func BenchmarkShuffleSlice(b *testing.B) {
	for _, size := range []int{16, 256, 4096} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			for _, mode := range []string{"default", "seeded", "secure"} {
				b.Run(mode, func(b *testing.B) {
					var g *Rand
					switch mode {
					case "seeded":
						g = NewSeeded([32]byte{1})
					case "secure":
						g = NewSecure()
					}
					values := make([]int, size)
					for i := range values {
						values[i] = i
					}
					b.ReportAllocs()
					for b.Loop() {
						g.ShuffleSlice(values)
					}
					runtime.KeepAlive(values)
				})
			}
		})
	}
}

func BenchmarkSampleIndices(b *testing.B) {
	for _, tc := range []struct {
		name       string
		population int
		count      int
	}{
		{"small", 1_000_000, 8},
		{"sparse", 1_000_000, 64},
		{"dense", 1024, 512},
		{"full", 1024, 1024},
	} {
		b.Run(tc.name, func(b *testing.B) {
			dst := make([]int, tc.count)
			b.ReportAllocs()
			for b.Loop() {
				if err := SampleIndices(dst, tc.population); err != nil {
					b.Fatal(err)
				}
			}
			runtime.KeepAlive(dst)
		})
	}
}

func BenchmarkPartialSamples(b *testing.B) {
	for _, tc := range []struct {
		name              string
		count, population int
	}{
		{"small", 8, 1_000_000},
		{"sparse17", 17, 1_000_000},
		{"sparse64", 64, 1_000_000},
		{"sparse65", 65, 1_000_000},
		{"sparse256", 256, 1_000_000},
		{"sparse4096", 4096, 1_000_000},
		{"quarter", 4096, 16384},
		{"large", 40960, 100000},
		{"dense64", 64, 128},
		{"dense512", 512, 1024},
	} {
		for _, mode := range []string{"fast", "secure"} {
			b.Run(tc.name+"/"+mode, func(b *testing.B) {
				g := NewFast()
				if mode == "secure" {
					g = NewSecure()
				}
				dst := make([]int, tc.count)
				b.ReportAllocs()
				for b.Loop() {
					if err := g.SampleIndices(dst, tc.population); err != nil {
						b.Fatal(err)
					}
				}
				runtime.KeepAlive(dst)
			})
		}
	}
}
