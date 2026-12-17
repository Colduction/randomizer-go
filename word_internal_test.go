package randomizer

import (
	"bytes"
	"math/bits"
	"slices"
	"testing"
)

type wordSequence struct {
	t      *testing.T
	values []uint64
	i      int
}

func (s *wordSequence) Uint64() uint64 {
	if s.i == len(s.values) {
		s.t.Fatal("word sampler exhausted scripted source")
	}
	x := s.values[s.i]
	s.i++
	return x
}

func wordForRank(rank, bound uint64) uint64 {
	x, _ := bits.Div64(rank, 1<<63, bound)
	return x
}

func TestWordWeightedTransitionsExhaustive(t *testing.T) {
	characters := [...]byte{0, 127, 255}
	for a := 1; a <= 4; a++ {
		for b := 1; b <= 4; b++ {
			for c := 1; c <= 4; c++ {
				weights := [...]int{a, b, c}
				var dictionary []byte
				for i, weight := range weights {
					dictionary = append(dictionary, bytes.Repeat([]byte{characters[i]}, weight)...)
				}
				for previous, excluded := range weights {
					var firstRank uint64
					for _, weight := range weights[:previous] {
						firstRank += uint64(weight)
					}
					bound := len(dictionary) - excluded
					var counts [256]int
					for rank := range bound {
						source := &wordSequence{t: t, values: []uint64{
							wordForRank(firstRank, uint64(len(dictionary))),
							wordForRank(uint64(rank), uint64(bound)),
						}}
						w := WordGenerator{provider: New(source).provider, mode: NoAdjacentRepeats}
						out := w.CustomBytes(dictionary, 2)
						if out[0] != characters[previous] || out[1] == out[0] || source.i != 2 {
							t.Fatalf("weights=%v previous=%d rank=%d output=%x source calls=%d", weights, previous, rank, out, source.i)
						}
						counts[out[1]]++
					}
					for i, weight := range weights {
						want := weight
						if i == previous {
							want = 0
						}
						if counts[characters[i]] != want {
							t.Fatalf("weights=%v previous=%d byte=%d count=%d want=%d", weights, previous, characters[i], counts[characters[i]], want)
						}
					}
				}
			}
		}
	}
}

func TestWordIndependentTuplesExhaustive(t *testing.T) {
	for n := 2; n <= 16; n++ {
		dictionary := make([]byte, n)
		for i := range dictionary {
			dictionary[i] = byte(i)
		}
		bound := n * n * n
		seen := make(map[string]bool, bound)
		for rank := range bound {
			x := uint64(rank)
			if n&(n-1) != 0 {
				x = wordForRank(uint64(rank), uint64(bound))
			}
			source := &wordSequence{t: t, values: []uint64{x}}
			w := WordGenerator{provider: New(source).provider}
			out := w.CustomBytes(dictionary, 3)
			if seen[string(out)] || source.i != 1 {
				t.Fatalf("base=%d rank=%d duplicate tuple=%x or source calls=%d", n, rank, out, source.i)
			}
			seen[string(out)] = true
		}
		if len(seen) != bound {
			t.Fatalf("base=%d tuples=%d want=%d", n, len(seen), bound)
		}
	}
}

func TestWordForcedRejection(t *testing.T) {
	for _, tc := range []struct {
		dictionary string
		mode       WordMode
		values     []uint64
		want       string
	}{
		{"ABC", IndependentSymbols, []uint64{0, ^uint64(0)}, "CC"},
		{"ABCD", NoAdjacentRepeats, []uint64{^uint64(0), 0, ^uint64(0)}, "DCD"},
		{"AABC", NoAdjacentRepeats, []uint64{wordForRank(2, 4), 0, ^uint64(0)}, "BC"},
	} {
		source := &wordSequence{t: t, values: tc.values}
		w := WordGenerator{provider: New(source).provider, mode: tc.mode}
		if got := w.Custom(tc.dictionary, len(tc.want)); got != tc.want || source.i != len(tc.values) {
			t.Fatalf("mode=%v dictionary=%q output=%q calls=%d, want %q/%d", tc.mode, tc.dictionary, got, source.i, tc.want, len(tc.values))
		}
	}
}

func TestWordExtremeSkewDoesNotRetry(t *testing.T) {
	dictionary := append(bytes.Repeat([]byte{'A'}, 100000), 'B')
	source := &wordSequence{t: t, values: []uint64{^uint64(0)}}
	w := WordGenerator{provider: New(source).provider, mode: NoAdjacentRepeats}
	out := w.CustomBytes(dictionary, 4096)
	for i, c := range out {
		want := byte('B')
		if i%2 != 0 {
			want = 'A'
		}
		if c != want {
			t.Fatalf("byte %d = %q, want %q", i, c, want)
		}
	}
	if source.i != 1 {
		t.Fatalf("source calls=%d, want 1", source.i)
	}
}

func TestWordPowerOfTwoUsesAllLanes(t *testing.T) {
	source := &wordSequence{t: t, values: []uint64{0xfedcba9876543210}}
	w := WordGenerator{provider: New(source).provider}
	if got := w.String(HexLowerAlphabet, 16); got != "0123456789abcdef" || source.i != 1 {
		t.Fatalf("hex lanes=%q calls=%d", got, source.i)
	}
}

func TestWordBatchThresholds(t *testing.T) {
	for n := uint64(2); n <= 256; n++ {
		spec := batchSpecs[n]
		product := uint64(1)
		for k := 1; k <= int(spec.k); k++ {
			product *= n
			threshold := -product % product
			for _, lo := range []uint64{0, threshold - 1, threshold, threshold + 1, spec.threshold - 1, spec.threshold} {
				if spec.accept(lo, n, k) != (lo >= threshold) {
					t.Fatalf("alphabet=%d length=%d low=%d threshold=%d", n, k, lo, threshold)
				}
			}
		}
	}
}

func TestWordDictionaryBoundaries(t *testing.T) {
	for _, size := range []int{255, 256, 257, 511, 512, 513, 1025} {
		dictionary := bytes.Repeat([]byte{255}, size)
		dictionary[0], dictionary[1], dictionary[size-1] = 0, 127, 0
		sorted := bytes.Clone(dictionary)
		slices.Sort(sorted)
		eligible := make([]byte, 0, size)
		for _, mode := range []WordMode{IndependentSymbols, NoAdjacentRepeats} {
			if mode == IndependentSymbols && size <= 256 {
				continue
			}
			values := make([]uint64, size)
			want := make([]byte, size)
			for i := range want {
				eligible = eligible[:0]
				for _, c := range sorted {
					if mode == NoAdjacentRepeats && i > 0 && c == want[i-1] {
						continue
					}
					eligible = append(eligible, c)
				}
				rank := i % len(eligible)
				values[i] = wordForRank(uint64(rank), uint64(len(eligible)))
				want[i] = eligible[rank]
			}
			source := &wordSequence{t: t, values: values}
			w := New(source).Word.WithMode(mode)
			storage := make([]byte, len(want))
			copy(storage, dictionary)
			got := w.AppendCustom(storage[:0], storage[:size], len(want))
			if !bytes.Equal(got, want) || source.i != len(want) {
				t.Fatalf("mode=%d size=%d differs from weighted ranks after %d draws", mode, size, source.i)
			}
		}
	}
}

func TestWordConstantDictionaryNeedsNoEntropy(t *testing.T) {
	for _, mode := range []WordMode{IndependentSymbols, NoAdjacentRepeats} {
		for _, dictionary := range []string{"A", "AA", string(bytes.Repeat([]byte{'A'}, 300))} {
			source := &wordSequence{t: t}
			w := WordGenerator{provider: New(source).provider, mode: mode}
			if got := w.Custom(dictionary, 1); got != "A" {
				t.Fatalf("mode=%v size=%d constant word=%q", mode, len(dictionary), got)
			}
		}
	}
}

func TestWordDirectRefill(t *testing.T) {
	dictionary := bytes.Repeat([]byte("AABC"), 128)
	const first = 2<<18 | 2<<27 | 3<<36
	for second, want := range map[uint64]string{
		2 << 9:   "ABCAB",
		3:        "ABCA",
		3 | 3<<9: "ABC",
	} {
		var out [5]byte
		source := &wordSequence{t: t, values: []uint64{first, second}}
		p := New(source).provider
		accepted := fillDirect(out[:], dictionary, NoAdjacentRepeats, p)
		if got := string(out[:accepted]); got != want || source.i != 2 {
			t.Fatalf("refill %d gave %q after %d draws, want %q after 2 draws", second, got, source.i, want)
		}
		if accepted < len(out) {
			source.values = append(source.values, ^uint64(0), ^uint64(0))
			fillWeighted(out[:], []byte("ABC"), []uint64{0, 256, 384, 512}, true, accepted, p)
			continued := "ABCBC"
			if accepted == 4 {
				continued = "ABCAC"
			}
			if got := string(out[:]); got != continued || source.i != 2+len(out)-accepted {
				t.Fatalf("continuation of %q gave %q", want, got)
			}
		}
	}
}

func TestWordCumulativeRanks(t *testing.T) {
	var cumulative [256]uint64
	var total uint64
	for i := range cumulative {
		total += uint64(i%7 + 1)
		cumulative[i] = total
		var want int
		for rank := range total {
			if rank == cumulative[want] {
				want++
			}
			if got := cumulativeIndex(cumulative[:i+1], rank); got != want {
				t.Fatalf("size=%d rank=%d got %d, want %d", i+1, rank, got, want)
			}
		}
	}
}
