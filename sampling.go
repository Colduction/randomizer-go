package randomizer

import (
	"errors"
	"math/bits"
)

// ErrInvalidSample indicates a negative population or a destination longer than the population.
var ErrInvalidSample = errors.New("invalid sample size")

// Shuffle permutes the slice in place, giving every permutation equal probability.
// It uses the default source and constant auxiliary space without heap allocations.
// Concurrent callers must use separate slice storage.
func Shuffle[T any](values []T) {
	(*Generator)(nil).Shuffle(values)
}

// Shuffle permutes the slice in place, giving every permutation equal probability.
// It uses constant auxiliary space without heap allocations.
// Concurrent callers must use separate slice storage.
// A nil receiver uses the default source.
func (g *Generator) Shuffle[T any](values []T) {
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

// shuffleBatched draws descending Fisher-Yates choices using Algorithm 4 of
// Brackett-Rozinsky and Lemire. The product of four bounds up to 2^15, or
// two up to 2^30, is below 2^60. Most draws need no division.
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
		bound := uint64(n)
		first, x := bits.Mul64(x, bound)
		second, x := bits.Mul64(x, bound-1)
		third, x := bits.Mul64(x, bound-2)
		fourth, x := bits.Mul64(x, bound-3)
		if x < 1<<60 {
			product := bound * (bound - 1) * (bound - 2) * (bound - 3)
			if x < product && x < -product%product {
				continue
			}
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

// drawPair extracts two independent choices with bounds n and n-1.
// Callers limit n to 2^30 so that n*(n-1) is below 2^60.
func drawPair(x, n uint64) (int, int, bool) {
	first, x := bits.Mul64(x, n)
	second, x := bits.Mul64(x, n-1)
	if x < 1<<60 {
		product := n * (n - 1)
		if x < product && x < -product%product {
			return 0, 0, false
		}
	}
	return int(first), int(second), true
}

// A full group needs one word, with at most two single swaps at the end.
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
	return (*Generator)(nil).SampleIndices(dst, population)
}

// SampleIndices fills the destination with distinct indices from [0, population),
// giving every ordered sample equal probability.
// It returns [ErrInvalidSample] without changing the destination or consuming
// randomness when the population is negative or smaller than the destination.
// Empty and full samples use constant space without heap allocations. Other samples
// use storage proportional to the sample size, independent of the population.
// A nil receiver uses the default source. Concurrent callers must use separate
// destination storage. A source panic may leave a partially filled destination.
func (g *Generator) SampleIndices(dst []int, population int) error {
	if population < 0 || len(dst) > population {
		return ErrInvalidSample
	}
	if len(dst) == 0 {
		return nil
	}
	if population == 1 {
		dst[0] = 0
		return nil
	}
	p := openProvider(g.source())
	defer p.close()
	if len(dst) == population {
		for i := range dst {
			dst[i] = i
		}
		shuffleValues(dst, p.provider)
	} else if len(dst) <= 16 {
		sampleFloyd(dst, population, p.provider)
	} else {
		samplePartial(dst, population, p.provider)
	}
	return nil
}

// Floyd visits growing bounds. For batched draws, process the descending
// choices from right to left. Streaming sources keep their forward draw order.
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

// samplePartial stores the descending Fisher-Yates choices in the output
// buffer, then resolves the swaps using a dense or sparse permutation.
func samplePartial(dst []int, population int, p provider) {
	sampleChoices(dst, population, p)
	switch {
	case population-len(dst) <= len(dst):
		sampleDense(dst, population)
	case len(dst) <= 64:
		sampleSmallSparse(dst, population)
	default:
		sampleSparse(dst, population)
	}
}

func sampleChoices(dst []int, population int, p provider) {
	secure := secureWordBuffer(p)
	if _, reader := p.(*readerStream); !reader && population <= 1<<30 {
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

// The stack table holds at most 64 mappings and stays at most half full.
// Keys are stored plus one so that zero always denotes a free slot, even
// when sampling index zero in a population of maximum int size.
func sampleSmallSparse(dst []int, population int) {
	var keys, values [128]int
	for i, j := range dst {
		last := population - i - 1
		slot := sampleSlot(&keys, j)
		value := j
		if keys[slot] != 0 {
			value = values[slot]
		}
		tail := sampleSlot(&keys, last)
		replacement := last
		if keys[tail] != 0 {
			replacement = values[tail]
		}
		keys[slot], values[slot] = j+1, replacement
		dst[i] = value
	}
}

func sampleSlot(keys *[128]int, index int) int {
	slot := index & 127
	for keys[slot] != 0 && keys[slot] != index+1 {
		slot = (slot + 1) & 127
	}
	return slot
}

// Each step retires the last index permanently. Keeping its stale mapping
// costs at most one entry per draw and avoids a map deletion.
func sampleSparse(dst []int, population int) {
	remap := make(map[int]int, len(dst))
	for i, j := range dst {
		remaining := population - i
		value, ok := remap[j]
		if !ok {
			value = j
		}
		last := remaining - 1
		replacement, ok := remap[last]
		if !ok {
			replacement = last
		}
		if j != last {
			remap[j] = replacement
		}
		dst[i] = value
	}
}

// sampleDense performs the same partial Fisher-Yates swaps as sampleSparse
// when the entire permutation fits in twice the sample size. A population
// of 2^16 still fits in 16-bit slots because the last index is 2^16-1.
func sampleDense(dst []int, population int) {
	var local [1024]uint16
	switch {
	case population <= len(local):
		samplePool(dst, local[:population])
	case population <= 1<<16:
		samplePool(dst, make([]uint16, population))
	default:
		samplePool(dst, make([]int, population))
	}
}

func samplePool[T uint16 | int](dst []int, pool []T) {
	for i := range pool {
		pool[i] = T(i)
	}
	for i, j := range dst {
		remaining := len(pool) - i
		dst[i] = int(pool[j])
		pool[j] = pool[remaining-1]
	}
}
