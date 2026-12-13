package randomizer

import (
	"errors"
	"math/bits"
)

var (
	// ErrInvalidWeights indicates empty weights or weights whose sum is zero.
	ErrInvalidWeights = errors.New("weights must contain positive mass")

	// ErrWeightOverflow indicates that the total weight exceeds the unsigned 64-bit range.
	ErrWeightOverflow = errors.New("total weight exceeds uint64 range")
)

// Weighted is an immutable discrete distribution whose outcome probabilities
// are proportional to nonnegative integer weights.
// Construction takes linear time and storage; draws take expected constant time
// and allocate no storage. It is safe for concurrent draws when the supplied
// [Generator] supports concurrent use. The zero value has no outcomes.
type Weighted struct {
	thresholds []uint64
	aliases    []int
	total      uint64
	rejection  uint64
}

// NewWeighted constructs an exact integer alias table without retaining the input.
// Zero individual weights are valid and their outcomes are never selected.
// Empty input and an all-zero total return [ErrInvalidWeights].
// A total exceeding the unsigned 64-bit range returns [ErrWeightOverflow].
// Every distribution whose total fits that range is supported, including weights
// whose products with the outcome count exceed the unsigned 64-bit range.
//
// During construction aliases link two stacks of underfull and
// full-or-larger columns. Every pairing removes one column of mass.
// As long as an underfull column remains, at least one other can supply
// the deficit. The remaining full columns never use their aliases. Only the underfull
// stack needs an end marker. The large stack always has a head when read.
func NewWeighted(weights []uint64) (*Weighted, error) {
	var total uint64
	for _, weight := range weights {
		var carry uint64
		total, carry = bits.Add64(total, weight, 0)
		if carry != 0 {
			return nil, ErrWeightOverflow
		}
	}
	if total == 0 {
		return nil, ErrInvalidWeights
	}
	thresholds := make([]uint64, len(weights))
	aliases := make([]int, len(weights))
	var high []uint64
	upper, product := bits.Mul64(uint64(len(weights)), total)
	if upper != 0 {
		high = make([]uint64, len(weights))
	}
	small, large := -1, 0
	for i, weight := range weights {
		hi, lo := bits.Mul64(uint64(len(weights)), weight)
		thresholds[i] = lo
		if hi != 0 {
			high[i] = hi
		}
		if hi == 0 && lo < total {
			aliases[i], small = small, i
		} else {
			aliases[i], large = large, i
		}
	}
	var partial uint64
	for small >= 0 {
		s := small
		small = aliases[s]
		aliases[s] = large
		partial |= thresholds[s]
		var borrow uint64
		thresholds[large], borrow = bits.Sub64(thresholds[large], total-thresholds[s], 0)
		if high != nil {
			high[large] -= borrow
			if high[large] != 0 {
				continue
			}
		}
		if thresholds[large] < total {
			l := large
			large = aliases[l]
			aliases[l], small = small, l
		}
	}
	w := &Weighted{thresholds: thresholds, aliases: aliases, total: total, rejection: separateDraws}
	if partial != 0 && upper == 0 && product <= 1<<60 {
		w.rejection = -product % product
	}
	return w, nil
}

// A product of at most 2^60 limits rejection to less than one word in
// sixteen. Wider tables use separate draws to avoid overflow or frequent retries.
// Tables with only empty and full columns never need a second draw.
const separateDraws = ^uint64(0)

// Index returns an outcome index using the supplied generator, or -1 when the
// receiver is nil or has no outcomes. A nil generator selects the default source.
// It draws independent bounded column and threshold values; no floating-point
// rounding can erase a positive outcome probability.
func (w *Weighted) Index(g *Generator) int {
	if w == nil || len(w.thresholds) == 0 {
		return -1
	}
	if len(w.thresholds) == 1 {
		return 0
	}
	if (g == nil || g.provider == nil) && w.rejection != separateDraws {
		return w.indexPair(fastProvider{})
	}
	p := openProvider(g.source())
	defer p.close()
	if _, reader := p.provider.(*readerStream); !reader && w.rejection != separateDraws {
		return w.indexPair(p.provider)
	}
	return w.indexSeparate(p.provider)
}

// indexPair uses a mixed-radix draw for the Cartesian product of columns
// and coins. Rejecting the incomplete interval makes every pair equiprobable.
func (w *Weighted) indexPair(p provider) int {
	for {
		column, low := bits.Mul64(p.Uint64(), uint64(len(w.thresholds)))
		coin, tail := bits.Mul64(low, w.total)
		if tail >= w.rejection {
			index := w.aliases[column]
			if coin < w.thresholds[column] {
				index = int(column)
			}
			return index
		}
	}
}

func (w *Weighted) indexSeparate(p provider) int {
	column := int(uniformUint64n(uint64(len(w.thresholds)), p))
	threshold := w.thresholds[column]
	if threshold == w.total {
		return column
	}
	if threshold != 0 && uniformUint64n(w.total, p) < threshold {
		return column
	}
	return w.aliases[column]
}
