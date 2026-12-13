# Current performance

Measured on 2026-12-13 with Go 1.27.5 on Windows/AMD64, AMD Ryzen 9 7950X
(16 cores, 32 logical processors), `CGO_ENABLED=1`, no workspace or extra
`GOFLAGS`. Timings are medians of six 100 ms samples at `-cpu=1`.
Setup and buffer allocation occur outside the timed loops except where
construction is the operation being measured. Local timings depend on CPU
and system load. The profile runs are separate from the timing runs.

## Construction

Each benchmark retains the returned pointer so the generator escapes.
The custom-source rows include creation of the indicated input.

| Operation                           |   Median | B/op | Allocations/op |
| ----------------------------------- | -------: | ---: | -------------: |
| `New()`                             | 12.13 ns |   80 |              1 |
| `NewSecure()`                       |  12.6 ns |   80 |              1 |
| `NewSeeded(seed)`                   |  97.2 ns |  424 |              3 |
| `FromSource(rand.NewPCG(1, 2))`     | 28.29 ns |  120 |              3 |
| `FromReader(rand.NewChaCha8(seed))` | 97.62 ns |  432 |              3 |

Construct once and share the generator. Mutable custom sources and readers
are synchronized within that generator. Construction consumes no random output.

## Numbers

Package-level functions use the fast source.

| Operation                            |   Median | B/op | Allocations/op |
| ------------------------------------ | -------: | ---: | -------------: |
| `Int[int64]`                         | 3.489 ns |    0 |              0 |
| `Uint[uint64]`                       | 3.466 ns |    0 |              0 |
| `IntInterval[int64](-100000,100000)` | 4.381 ns |    0 |              0 |
| `UintInterval[uint64](100,1000000)`  | 4.479 ns |    0 |              0 |
| `Float32`                            | 3.659 ns |    0 |              0 |
| `Float64`                            | 3.488 ns |    0 |              0 |

Bulk fills below write 256 values to caller-owned storage.

| Operation                             |   Median | B/op | Allocations/op |
| ------------------------------------- | -------: | ---: | -------------: |
| Fast `FillUintInterval`, `[0,1000)`   | 316.4 ns |    0 |              0 |
| Seeded `FillUintInterval`, `[0,1000)` | 299.9 ns |    0 |              0 |
| Secure `FillUintInterval`, `[0,1000)` | 451.1 ns |    0 |              0 |
| Secure `FillUint[uint8]`              | 169.4 ns |    0 |              0 |
| Secure `FillFloat64`                  | 662.8 ns |    0 |              0 |

Secure fills use up to 1 KiB of stack scratch for random bytes. A secure
`[]byte` fill can write directly into the destination. Synchronized sources
hold one lock per batch.

## Words

Alphanumeric `Word.Append` with sufficient caller capacity uses zero heap
allocations in both modes.

|     Length | Independent symbols | `NoAdjacentRepeats` |
| ---------: | ------------------: | ------------------: |
|   16 bytes |            22.07 ns |            31.55 ns |
|  256 bytes |            231.2 ns |            374.4 ns |
| 4096 bytes |            3.471 us |            5.769 us |

Both custom benchmarks below generate 256 bytes without adjacent repeats.
The skewed dictionary has 100,000 copies of A followed by B and C.

| Operation                         |   Median | B/op | Allocations/op |
| --------------------------------- | -------: | ---: | -------------: |
| `Custom("AABCXYZ9", 256)`         | 1.684 us |  256 |              1 |
| `AppendCustom`, skewed dictionary | 4.697 us |    0 |              0 |

Small weighted dictionaries can map ranks directly to bytes. Larger ones
use cumulative weights over at most 256 distinct bytes. A run of identical
bytes is counted in blocks. For weights $w_x$, total $W$ and previous byte
$y$, each eligible $x$ has probability $w_x/(W-w_y)$.

## Sources, shuffle, and weighted choice

Buffers and tables are prepared before timing. Each workload in this table
uses zero heap allocations. The weighted distribution has 256 outcomes with
weight `i+1` for outcome `i`.

| Source              | Read 256 bytes | Shuffle 256 items | Weighted draw | Public IPv6 | Append IMEI |
| ------------------- | -------------: | ----------------: | ------------: | ----------: | ----------: |
| Fast                |         117 ns |          456.9 ns |      6.716 ns |    12.88 ns |    21.45 ns |
| Seeded ChaCha8      |       106.3 ns |          420.6 ns |       10.5 ns |    16.66 ns |    35.34 ns |
| Secure              |         169 ns |          505.4 ns |      58.33 ns |    63.65 ns |    74.45 ns |
| Reader, ChaCha8     |       106.1 ns |          1.036 us |      27.86 ns |    25.77 ns |    49.33 ns |
| Reader, crypto/rand |       168.5 ns |          2.346 us |      126.8 ns |    128.8 ns |    194.8 ns |

`NewWeighted` with weights cycling through 1 to 7 uses the alias array as
construction workspace. Only tables whose total times length exceeds a
64-bit word need a temporary high-word array. Repeated draws allocate no
storage. The retained-heap benchmark keeps sixteen 4,096-outcome tables live.

| Operation     |   Median |  B/op | Allocations/op |
| ------------- | -------: | ----: | -------------: |
| 1 outcome     | 25.48 ns |    80 |              3 |
| 16 outcomes   | 76.43 ns |   320 |              3 |
| 256 outcomes  | 887.5 ns |  4160 |              3 |
| 4096 outcomes | 13.25 us | 65600 |              3 |

## Ordered samples

`SampleIndices` uses caller-owned storage and the fast source here.

| Operation       |   Median | B/op | Allocations/op |
| --------------- | -------: | ---: | -------------: |
| 8 of 1,000,000  |  45.3 ns |    0 |              0 |
| 64 of 1,000,000 | 543.5 ns |    0 |              0 |
| 512 of 1,024    | 1.899 us |    0 |              0 |
| 1,024 of 1,024  | 2.141 us |    0 |              0 |

Partial samples up to 16 elements use ordered Floyd sampling. Larger partial
samples use a partial Fisher-Yates permutation. A contiguous pool is used
when at least half the population is requested. A pool of up to 1,024 indices
fits on the stack. For sparser requests a 128-slot stack
table handles up to 64 draws. Larger sparse requests use a Go map. Retired
indices cannot be drawn again, so their mappings can remain until return.

## Exact range reduction

For uniform source words, let $B=2^{64}$ and let $P$ be the product of a
batch's bounds. Widening multiplication computes the choices as mixed-radix
digits. Rejecting low products below $B\bmod P$ leaves exactly
$\lfloor B/P\rfloor$ words per tuple. The batched shuffle and paired sampling paths
cap $P$ at $2^{60}$, so the rejection probability is below $1/16$.
There is no floating-point rounding in these choices.

| Algorithm                                                                                                 | Expected time              | Auxiliary space | Exactness and limits                                                                         |
| --------------------------------------------------------------------------------------------------------- | -------------------------- | --------------- | -------------------------------------------------------------------------------------------- |
| [Lemire, 2019, ACM TOMACS](https://arxiv.org/abs/1805.10941)                                              | $O(1)$ per draw            | $O(1)$          | Unbiased for positive bounds. Rejection needs a progressing source.                          |
| [Brackett-Rozinsky and Lemire, 2025, Software: Practice and Experience](https://arxiv.org/abs/2408.06213) | $O(n)$ per shuffle         | $O(1)$          | Check the joint product before committing swaps. Large bounds use smaller batches.           |
| [Draper and Saad, 2026, SODA](https://www.cs.cmu.edu/~fsaad/assets/papers/2026-DraperEtAl-SODA.pdf)       | $O(n)$ per shuffle         | $O(1)$          | Reader shuffles recycle entropy within a single call. Failed reads can leave partial output. |
| [Vose, 1991, IEEE TSE](https://doi.org/10.1109/32.92917)                                                  | $O(n)$ setup, $O(1)$ draws | $O(n)$ table    | Exact scaled masses use up to 128 bits. Totals above uint64 return an error.                 |

## Network and telecom

These cases use the fast source with caller storage where applicable.
Decimal formatting emits digit pairs, a technique also used in the
[Linux kernel formatter](https://github.com/torvalds/linux/blob/master/lib/vsprintf.c#L222).

| Operation                                 |   Median | B/op | Allocations/op |
| ----------------------------------------- | -------: | ---: | -------------: |
| Buffered `IPv4Any`                        | 6.493 ns |    0 |              0 |
| Buffered `IPv6Global`                     | 12.41 ns |    0 |              0 |
| `netip.Addr`, `IPv4Any`                   | 6.508 ns |    0 |              0 |
| `netip.Addr`, `IPv6Global`                | 16.38 ns |    0 |              0 |
| IPv6 host in `2001:db8::/32`, `net.IPNet` | 12.49 ns |    0 |              0 |
| Buffered MAC                              | 8.485 ns |    0 |              0 |
| Append IMEI                               | 21.36 ns |    0 |              0 |
| ICCID string                              | 41.05 ns |   24 |              1 |
| Bluetooth RPA, one warm key               | 25.77 ns |    0 |              0 |
| Bluetooth RPA, alternating two keys       | 86.41 ns |  544 |              2 |
| Bluetooth RPA, alternating sixteen keys   | 86.51 ns |  544 |              2 |

The cipher cache retains one key. Changing keys constructs AES schedules.

## Validation

Tests passed on Windows AMD64 and 386. Statement coverage on AMD64 was
99.9% in the main package and 92.1% in the registry generator.
The race detector covered the suite and parallel benchmarks at one and
sixteen workers. All five fuzz targets passed bounded five-second runs
with four workers each.

The tests enumerate batched shuffles through eight elements and small
ordered samples, compare sparse permutations with dense ones, and check
alias-table mass using arbitrary-precision integers. Independent reduced-width
checks verified 58,590 alias distributions and 224 mixed-radix partitions.
These are finite checks of exact invariants.

`go vet`, `go fix -diff`, gopls, Staticcheck 2026.2.2, and golangci-lint
2.15.0 reported no outstanding diagnostics. The Staticcheck matrix also
covered Linux AMD64 and ARM64 and macOS ARM64.

The retained-heap profile attributed 1,025 KiB to the sixteen live
weighted tables. With sixteen workers sharing one seeded generator, the
mutex and blocking profiles show contention at the batch lock. Each call
holds that lock to preserve stream ordering. Independent generators with
different seeds avoid that lock when the workload permits separate streams.
Parallel throughput cannot predict individual call latency.

## Reproduce

Run from the repository root in PowerShell:

```powershell
New-Item -ItemType Directory -Force .profiles/current | Out-Null
go test -count=1 ./...
go test -c -o .profiles/current/randomizer.test.exe .

$bench = '^Benchmark(Number|Network|ProviderRead|Telecom|SourceWorkloads|NumericBulk|NumericPacked|SampleIndices|PartialSamples|Shuffle|WeightedIndex|WeightedConstruction|HardwareRPAKeys|WordModes|WordCustomNoAdjacent|WordWeightedNoAdjacentSkew|GeneratorConstruction)'
& ./.profiles/current/randomizer.test.exe '-test.run=^$' "-test.bench=$bench" '-test.benchmem' '-test.benchtime=100ms' '-test.count=6' '-test.cpu=1' |
    Out-File .profiles/current/benchmarks.txt -Encoding utf8
benchstat .profiles/current/benchmarks.txt

& ./.profiles/current/randomizer.test.exe '-test.run=^$' '-test.bench=^Benchmark(SourceWorkloads|NumericBulk|SampleIndices|WeightedConstruction)$' '-test.benchtime=100ms' '-test.cpu=1' '-test.cpuprofile=.profiles/current/cpu.pprof'
& ./.profiles/current/randomizer.test.exe '-test.run=^$' '-test.bench=^Benchmark(SourceWorkloads|NumericPacked|SampleIndices|WeightedConstruction|HardwareRPAKeys)$' '-test.benchtime=100ms' '-test.cpu=1' '-test.memprofilerate=1' '-test.memprofile=.profiles/current/allocations.pprof'
& ./.profiles/current/randomizer.test.exe '-test.run=^$' '-test.bench=^BenchmarkWeightedRetained$' '-test.benchtime=200ms' '-test.cpu=1' '-test.memprofilerate=1' '-test.memprofile=.profiles/current/heap.pprof'
& ./.profiles/current/randomizer.test.exe '-test.run=^$' '-test.bench=^BenchmarkParallelSources$/^Seeded$' '-test.benchtime=1s' '-test.cpu=16' '-test.mutexprofile=.profiles/current/mutex.pprof'
& ./.profiles/current/randomizer.test.exe '-test.run=^$' '-test.bench=^BenchmarkParallelSources$/^Seeded$' '-test.benchtime=1s' '-test.cpu=16' '-test.blockprofile=.profiles/current/block.pprof'

go tool pprof -top .profiles/current/randomizer.test.exe .profiles/current/cpu.pprof
go tool pprof -alloc_space .profiles/current/randomizer.test.exe .profiles/current/allocations.pprof
go tool pprof -inuse_space .profiles/current/randomizer.test.exe .profiles/current/heap.pprof
go tool pprof -top .profiles/current/randomizer.test.exe .profiles/current/mutex.pprof
```

Retain the matching executable with its profiles. Record the toolchain, platform,
CPU, payload size, source mode, and worker count when collecting measurements.
