package randomizer

import (
	"io"
	"math/rand/v2"
)

// Rand binds all operations to one source. Its zero value and methods on
// a nil receiver use the fast package source. A pointer implements both
// [math/rand/v2.Source] and [io.Reader].
//
// A generator and its handles support concurrent use with separate output
// storage. Leave the handles unchanged while sharing them. Copies share the
// underlying stream. A custom source or reader must not call back into the
// same generator while it holds the stream lock.
//
// Identical seeds and sequential calls reproduce results within one version.
// Concurrent ordering and sequences across versions are unspecified.
// A reader failure panics during generation except in [Rand.Read],
// which returns the count and error. Output may be partially written.
type Rand struct {
	// Network generates network values using this generator's source.
	Network NetworkGenerator

	// Telecom generates telecom identifiers using this generator's source.
	Telecom TelecomGenerator

	provider provider

	// Word generates byte strings using this generator's source.
	Word WordGenerator
}

// NewFast returns a generator using the package's fast random source.
// Use [NewSecure] for secrets or [NewSeeded] for reproducible sequential calls.
func NewFast() *Rand {
	return new(Rand)
}

func newRand(provider provider) *Rand {
	return &Rand{
		Word:     WordGenerator{provider: provider},
		Network:  NetworkGenerator{provider: provider},
		Telecom:  TelecomGenerator{provider: provider},
		provider: provider,
	}
}

// NewSecure returns a generator backed by [crypto/rand].
// It never substitutes a noncryptographic source if entropy acquisition fails.
func NewSecure() *Rand {
	return newRand(cryptoProvider{})
}

// NewSeeded returns a synchronized, reproducible ChaCha8 generator.
// A seed, including an all-zero seed, is used exactly as supplied.
// Use [NewSecure] for security-sensitive values.
func NewSeeded(seed [32]byte) *Rand {
	return New(rand.NewChaCha8(seed))
}

// New returns a generator backed by the supplied [math/rand/v2.Source].
// Construction consumes no random words and preserves the source's algorithm and seed.
// Access is synchronized, with one lock per batch except for [Rand.Shuffle].
// Wrap a mutable source once and use it only through the returned generator or
// copied generation handles. Concurrent calls require separate output storage.
// A nil interface or nil [*Rand] panics. Other typed nil sources are invalid.
// Passing a [*Rand] binds its current word stream. If its underlying reader
// cannot supply a whole word, even a short [Rand.Read] panics.
func New(source rand.Source) *Rand {
	g, ok := source.(*Rand)
	if source == nil || ok && g == nil {
		panic("randomizer: nil source")
	}
	if ok {
		if p, shared := g.provider.(*uint64Provider); shared {
			return newRand(p)
		}
		source = g.source()
	}
	return newRand(&uint64Provider{stream: uint64Stream{source: source}})
}

// NewFromReader returns a generator backed by the supplied [io.Reader].
// Access is synchronized and uses [io.ReadFull] semantics.
// Wrap a mutable reader once and use it only through the returned generator or
// copied generation handles. Concurrent calls require separate output storage.
// A nil interface or nil [*Rand] panics. Other typed nil readers are invalid.
// Passing a [*Rand] binds its current byte stream.
// [Rand.Read] returns read counts and errors. Other generation methods panic
// on read failure and may leave partial output.
func NewFromReader(reader io.Reader) *Rand {
	g, ok := reader.(*Rand)
	if reader == nil || ok && g == nil {
		panic("randomizer: nil reader")
	}
	if ok {
		if p, shared := g.provider.(*readerProvider); shared {
			return newRand(p)
		}
		reader = g.source()
	}
	return newRand(&readerProvider{stream: readerStream{reader: reader}})
}

// Uint64 returns a uniform 64-bit word from the bound source.
// It lets [math/rand/v2.New] use this generator directly.
func (g *Rand) Uint64() uint64 {
	return g.source().Uint64()
}

// Uint32 returns a uniform 32-bit word. It reads four little-endian bytes
// from a reader or uses the high half of a 64-bit source word.
func (g *Rand) Uint32() uint32 {
	return g.source().Uint32()
}

func (g *Rand) source() provider {
	if g == nil {
		return fastProvider{}
	}
	return providerOrDefault(g.provider)
}

// Read fills the destination using the bound source and returns its count and
// error. A reader error may leave a partially filled destination.
// A source supplied to [New] can panic when asked for a word.
func (g *Rand) Read(out []byte) (int, error) {
	return g.source().Read(out)
}
