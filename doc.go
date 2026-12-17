// Package randomizer generates random numbers, byte strings, network data,
// telecom identifiers, permutations, and samples.
//
// Package functions, [NewFast], and the zero [Rand] use [math/rand/v2].
// For secrets use [NewSecure]. For reproducible sequential calls use [NewSeeded].
// [New] accepts a [math/rand/v2.Source] and [NewFromReader] accepts an [io.Reader].
// A [*Rand] implements both interfaces.
//
// [N] draws below a positive bound. [Range] draws between two endpoints.
// [Integer] uses all bits of the requested type, including the sign bit.
// [Fill], [FillN], and [FillRange] write directly into the caller's slice.
// [ShuffleSlice] permutes a slice in place. [SampleIndices] draws distinct indices.
//
// Unbiased sampling requires uniform independent source words. A custom
// source that never produces an acceptable word can block rejection sampling.
// Random results can repeat. Callers must synchronize overlapping writes.
package randomizer
