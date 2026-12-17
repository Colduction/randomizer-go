//go:build largemem && (amd64 || arm64)

package randomizer_test

import (
	"testing"

	"github.com/colduction/randomizer-go"
)

func TestSampleIndicesLargePopulation(t *testing.T) {
	const population = 1<<32 + 1
	dst := make([]int, population/4+1)
	if err := randomizer.New(fixedProvider(1)).SampleIndices(dst, population); err != nil {
		t.Fatal(err)
	}
	if dst[0] != 0 {
		t.Fatalf("first index = %d, want 0", dst[0])
	}
	for i, got := range dst[1:] {
		if want := population - 1 - i; got != want {
			t.Fatalf("index %d = %d, want %d", i+1, got, want)
		}
	}
}
