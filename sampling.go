package randomizer

import (
	"errors"
	"math/bits"
	"math/rand/v2"
	"slices"
)

// ErrInvalidSample indicates a negative population or a destination longer than the population.
var ErrInvalidSample = errors.New("invalid sample size")

// Perm returns a newly allocated uniform permutation of [0, n).
// A zero size returns a non-nil empty slice. A negative size panics.
func Perm(n int) []int { return (*Rand)(nil).Perm(n) }

// Perm returns a newly allocated uniform permutation of [0, n).
// A zero size returns a non-nil empty slice. A negative size panics.
// Use [Rand.SampleIndices] to reuse storage or draw a partial sample.
func (g *Rand) Perm(n int) []int {
	values := make([]int, n)
	g.fillPermutation(values)
	return values
}

func (g *Rand) fillPermutation(values []int) {
	for i := range values {
		values[i] = i
	}
	g.ShuffleSlice(values)
}

// Shuffle permutes n elements using the supplied swap function.
// A negative size panics. Use [ShuffleSlice] for a single slice.
func Shuffle(n int, swap func(i, j int)) { rand.Shuffle(n, swap) }

// Shuffle permutes n elements using the supplied swap function.
// A negative size panics. Each draw releases the source lock before the
// callback runs. Use [Rand.ShuffleSlice] for a single slice and one lock
// per permutation.
func (g *Rand) Shuffle(n int, swap func(i, j int)) {
	rand.New(g).Shuffle(n, swap)
}

// ShuffleSlice permutes the slice in place, giving every permutation equal probability.
// It uses the default source and constant auxiliary space without heap allocations.
// Concurrent callers must use separate slice storage.
func ShuffleSlice[T any](values []T) {
	(*Rand)(nil).ShuffleSlice(values)
}

// ShuffleSlice permutes the slice in place, giving every permutation equal probability.
// It uses constant auxiliary space without heap allocations.
// Concurrent callers must use separate slice storage.
// A nil receiver uses the default source. A source panic may leave a partial permutation.
//
// Batched Fisher-Yates steps follow Algorithm 4 of [Brackett-Rozinsky and Lemire (2025)].
// A batch of four bounds up to 2^15 or two up to 2^30 has product below 2^60.
// Rejecting incomplete batches before swapping preserves uniformity.
//
// [Brackett-Rozinsky and Lemire (2025)]: https://arxiv.org/abs/2408.06213
func (g *Rand) ShuffleSlice[T any](values []T) {
	if len(values) < 2 {
		return
	}
	p := openProvider(g.source())
	defer p.close()
	shuffleValues(values, p.provider)
}

func shuffleValues[T any](values []T, p provider) {
	switch p.(type) {
	case fastProvider, *uint64Stream:
		shuffleBatched(values, p, nil)
	case cryptoProvider:
		var words secureWords
		shuffleBatched(values, p, &words)
	case *readerStream:
		shuffleRecycled(values, p)
	default:
		shuffleDirect(values, p)
	}
}

func shuffleDirect[T any](values []T, p provider) {
	for i := len(values) - 1; i > 0; i-- {
		j := int(boundedFrom(p.Uint64(), uint64(i+1), p))
		values[i], values[j] = values[j], values[i]
	}
}

func shuffleBatched[T any](values []T, p provider, words *secureWords) {
	n := len(values)
	for n > 1<<30 {
		j := int(boundedFrom(p.Uint64(), uint64(n), p))
		n--
		values[n], values[j] = values[j], values[n]
	}
	for n > 1<<15 {
		x := shuffleWord(n, p, words)
		first, second, ok := drawPair(x, uint64(n))
		if !ok {
			continue
		}
		values[n-1], values[first] = values[first], values[n-1]
		values[n-2], values[second] = values[second], values[n-2]
		n -= 2
	}
	for n >= 4 {
		var x uint64
		if words != nil {
			x = words.next(n/4 + max(n%4-1, 0))
		} else {
			x = p.Uint64()
		}
		first, second, third, fourth, ok := drawQuad(x, uint64(n))
		if !ok {
			continue
		}
		values[n-1], values[first] = values[first], values[n-1]
		values[n-2], values[second] = values[second], values[n-2]
		values[n-3], values[third] = values[third], values[n-3]
		values[n-4], values[fourth] = values[fourth], values[n-4]
		n -= 4
	}
	for n > 1 {
		j := int(boundedFrom(shuffleWord(n, p, words), uint64(n), p))
		n--
		values[n], values[j] = values[j], values[n]
	}
}

func drawQuad(x, n uint64) (int, int, int, int, bool) {
	first, x := bits.Mul64(x, n)
	second, x := bits.Mul64(x, n-1)
	third, x := bits.Mul64(x, n-2)
	fourth, x := bits.Mul64(x, n-3)
	product := n * (n - 1) * (n - 2) * (n - 3)
	return int(first), int(second), int(third), int(fourth), x >= product || x >= -product%product
}

func drawPair(x, n uint64) (int, int, bool) {
	first, x := bits.Mul64(x, n)
	second, x := bits.Mul64(x, n-1)
	product := n * (n - 1)
	return int(first), int(second), x >= product || x >= -product%product
}

func shuffleWord(n int, p provider, words *secureWords) uint64 {
	if words == nil {
		return p.Uint64()
	}
	return words.next(n/4 + max(n%4-1, 0))
}

// SampleIndices fills the destination with distinct indices from [0, population),
// giving every ordered sample equal probability and using the default source.
// It returns [ErrInvalidSample] without changing the destination or consuming
// randomness when the population is negative or smaller than the destination.
// Auxiliary storage is proportional to the sample size, independent of the population.
func SampleIndices(dst []int, population int) error {
	return (*Rand)(nil).SampleIndices(dst, population)
}

// SampleIndices fills the destination with distinct indices from [0, population),
// giving every ordered sample equal probability.
// It returns [ErrInvalidSample] without changing the destination or consuming
// randomness when the population is negative or smaller than the destination.
// Empty and full samples use constant space without heap allocations. Other samples
// use storage proportional to the sample size, independent of the population.
// A nil receiver uses the default source. Concurrent callers must use separate
// destination storage. A source panic may leave a partially filled destination.
//
// Partial samples use [Bentley and Floyd's ordered construction] or partial
// Fisher-Yates swaps. The dense pool records only replacements. Zero denotes
// the original index because each replacement comes from a positive tail index.
// Sparse samples apply the swaps in reverse. Each new choice can match at most
// one index in the distinct suffix. That index moves to the newly available
// tail, preserving distinctness. A suffix already resolved this way remains
// unchanged when replayed after excessive hash collisions.
//
// [Bentley and Floyd's ordered construction]: https://doi.org/10.1145/30401.315746
func (g *Rand) SampleIndices(dst []int, population int) error {
	if population < 0 || len(dst) > population {
		return ErrInvalidSample
	}
	if len(dst) == 0 {
		return nil
	}
	if len(dst) == population {
		g.fillPermutation(dst)
		return nil
	}
	p := openProvider(g.source())
	defer p.close()
	if len(dst) <= 16 {
		sampleFloyd(dst, population, p.provider)
	} else {
		samplePartial(dst, population, p.provider)
	}
	return nil
}

func sampleFloyd(dst []int, population int, p provider) {
	switch p.(type) {
	case fastProvider, cryptoProvider:
		sampleFloydBatched(dst, population, p)
		return
	}
	for i := range dst {
		j := population - len(dst) + i
		t := int(boundedFrom(p.Uint64(), uint64(j+1), p))
		for previous := range i {
			if dst[previous] == t {
				dst[previous] = j
				break
			}
		}
		dst[i] = t
	}
}

func sampleFloydBatched(dst []int, population int, p provider) {
	sampleChoices(dst, population, p)
	for i := len(dst) - 2; i >= 0; i-- {
		t := dst[i]
		for j := i + 1; j < len(dst); j++ {
			if dst[j] == t {
				dst[j] = population - i - 1
				break
			}
		}
	}
}

const sampleStackSlots = 1024

func samplePartial(dst []int, population int, p provider) {
	sampleChoices(dst, population, p)
	switch {
	case population <= sampleStackSlots || (population-1)/4 < len(dst):
		sampleDense(dst, population)
	case len(dst) <= 1<<16-1:
		sampleSmallSparse(dst, population)
	default:
		sampleSparse(dst, population)
	}
}

func sampleChoices(dst []int, population int, p provider) {
	secure := secureWordBuffer(p)
	_, reader := p.(*readerStream)
	if !reader && population <= 1<<15 {
		for len(dst) >= 4 {
			var x uint64
			if secure != nil {
				x = secure.next(len(dst)/4 + (len(dst)%4+1)/2)
			} else {
				x = p.Uint64()
			}
			first, second, third, fourth, ok := drawQuad(x, uint64(population))
			if !ok {
				continue
			}
			dst[0], dst[1], dst[2], dst[3] = first, second, third, fourth
			dst = dst[4:]
			population -= 4
		}
	}
	if !reader && population <= 1<<30 {
		for len(dst) >= 2 {
			var x uint64
			if secure != nil {
				x = secure.next((len(dst) + 1) / 2)
			} else {
				x = p.Uint64()
			}
			first, second, ok := drawPair(x, uint64(population))
			if !ok {
				continue
			}
			dst[0], dst[1] = first, second
			dst = dst[2:]
			population -= 2
		}
	}
	for i := range dst {
		var x uint64
		if secure != nil {
			x = secure.next(len(dst) - i)
		} else {
			x = p.Uint64()
		}
		dst[i] = int(boundedFrom(x, uint64(population-i), p))
	}
}

func sampleSmallSparse(dst []int, population int) {
	var local [sampleStackSlots]uint16
	slots := local[:]
	if len(dst) > len(local)/4 {
		size := 4 << bits.Len(uint(len(dst)-1))
		slots = make([]uint16, size)
	}
	probes := len(dst)
	for i, j := range slices.Backward(dst) {
		slot := j & (len(slots) - 1)
		for slots[slot] != 0 {
			previous := int(slots[slot]) - 1
			if dst[previous] == j {
				last := population - i - 1
				dst[previous] = last
				tail := last & (len(slots) - 1)
				for slots[tail] != 0 {
					probes--
					tail = (tail + 1) & (len(slots) - 1)
				}
				slots[tail] = slots[slot]
				break
			}
			probes--
			slot = (slot + 1) & (len(slots) - 1)
		}
		slots[slot] = uint16(i + 1)
		if probes < 0 && len(dst) > len(local)/4 {
			sampleSparse(dst, population)
			return
		}
	}
}

func sampleSparse(dst []int, population int) {
	positions := make(map[int]int, len(dst))
	for i, j := range slices.Backward(dst) {
		if previous, ok := positions[j]; ok {
			last := population - i - 1
			dst[previous] = last
			positions[last] = previous
		}
		positions[j] = i
	}
}

func sampleDense(dst []int, population int) {
	var local [sampleStackSlots]uint16
	switch {
	case population <= len(local):
		samplePool(dst, local[:population])
	case population <= 1<<16:
		samplePool(dst, make([]uint16, population))
	case bits.UintSize == 64 && uint64(population) <= 1<<32:
		samplePool(dst, make([]uint32, population))
	default:
		samplePool(dst, make([]int, population))
	}
}

func samplePool[T uint16 | uint32 | int](dst []int, pool []T) {
	for i, j := range dst {
		last := len(pool) - i - 1
		value := int(pool[j])
		if value == 0 {
			value = j
		}
		replacement := int(pool[last])
		if replacement == 0 {
			replacement = last
		}
		dst[i] = value
		pool[j] = T(replacement)
	}
}
