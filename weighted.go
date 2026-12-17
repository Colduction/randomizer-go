package randomizer

import (
	"errors"
	"math/bits"
	"math/rand/v2"
)

var (
	// ErrInvalidWeights indicates empty weights or weights whose sum is zero.
	ErrInvalidWeights = errors.New("weights must contain positive mass")

	// ErrWeightOverflow indicates that the total weight exceeds the unsigned 64-bit range.
	ErrWeightOverflow = errors.New("total weight exceeds uint64 range")
)

// Weighted is an immutable discrete distribution whose outcome probabilities
// are proportional to nonnegative integer weights.
// Construction takes linear time and storage. Draws take expected constant time
// and allocate no storage. It is safe for concurrent draws when the supplied
// [Rand] supports concurrent use. The zero value has no outcomes.
type Weighted struct {
	columns   []weightedColumn
	total     uint64
	rejection uint64
}

type weightedColumn struct {
	threshold uint64
	alias     int
}

// NewWeighted constructs an exact integer alias table without retaining the input.
// Zero individual weights are valid and their outcomes are never selected.
// Empty input and an all-zero total return [ErrInvalidWeights].
// A total exceeding the unsigned 64-bit range returns [ErrWeightOverflow].
// Every distribution whose total fits that range is supported, including weights
// whose products with the outcome count exceed the unsigned 64-bit range.
//
// The [Vose alias method] links two stacks through the alias fields.
// A weight is underfull exactly when its product with the outcome count
// is less than the total. Comparing the weight with the integer quotient
// of the decremented total and the count avoids overflow. Each pairing
// removes one full column of mass, so a donor exists for every deficit.
//
// [Vose alias method]: https://doi.org/10.1109/32.92917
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
	columns := make([]weightedColumn, len(weights))
	var high []uint64
	upper, product := bits.Mul64(uint64(len(weights)), total)
	if upper != 0 {
		high = make([]uint64, len(weights))
		for i, weight := range weights {
			high[i], _ = bits.Mul64(uint64(len(weights)), weight)
		}
	}
	maxSmall := (total - 1) / uint64(len(weights))
	small, large := -1, 0
	for i, weight := range weights {
		columns[i].threshold = uint64(len(weights)) * weight
		if weight <= maxSmall {
			columns[i].alias, small = small, i
		} else {
			columns[i].alias, large = large, i
		}
	}
	var partial uint64
	for small >= 0 {
		s := small
		small = columns[s].alias
		columns[s].alias = large
		partial |= columns[s].threshold
		var borrow uint64
		columns[large].threshold, borrow = bits.Sub64(columns[large].threshold, total-columns[s].threshold, 0)
		if high != nil {
			high[large] -= borrow
			if high[large] != 0 {
				continue
			}
		}
		if columns[large].threshold < total {
			l := large
			large = columns[l].alias
			columns[l].alias, small = small, l
		}
	}
	w := &Weighted{columns: columns, total: total, rejection: separateDraws}
	if partial != 0 && upper == 0 && product <= 1<<60 {
		w.rejection = -product % product
	}
	return w, nil
}

const separateDraws = ^uint64(0)

// Index returns an outcome index using the supplied generator, or -1 when the
// receiver is nil or has no outcomes. A nil generator selects the default source.
// It draws independent bounded column and threshold values using integer arithmetic.
// A paired draw uses the mixed-radix construction of [Rand.ShuffleSlice] when
// the product of the bounds is at most 2^60. Reader-backed draws use separate
// choices. A deterministic column needs no separate threshold draw.
func (w *Weighted) Index(g *Rand) int {
	if w == nil || len(w.columns) == 0 {
		return -1
	}
	if len(w.columns) == 1 {
		return 0
	}
	if (g == nil || g.provider == nil) && w.rejection != separateDraws {
		for {
			if index := w.indexPair(rand.Uint64()); index >= 0 {
				return index
			}
		}
	}
	p := openProvider(g.source())
	defer p.close()
	if _, reader := p.provider.(*readerStream); !reader && w.rejection != separateDraws {
		for {
			if index := w.indexPair(p.Uint64()); index >= 0 {
				return index
			}
		}
	}
	return w.indexSeparate(p.provider)
}

func (w *Weighted) indexPair(x uint64) int {
	column, low := bits.Mul64(x, uint64(len(w.columns)))
	coin, tail := bits.Mul64(low, w.total)
	if tail < w.rejection {
		return -1
	}
	entry := w.columns[column]
	index := entry.alias
	if coin < entry.threshold {
		index = int(column)
	}
	return index
}

func (w *Weighted) indexSeparate(p provider) int {
	column := int(uniformUint64n(uint64(len(w.columns)), p))
	threshold := w.columns[column].threshold
	if threshold == w.total {
		return column
	}
	if threshold != 0 && uniformUint64n(w.total, p) < threshold {
		return column
	}
	return w.columns[column].alias
}
