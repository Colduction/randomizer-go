# Performance and correctness

Reuse a generator and give each caller its own output buffer. See the [API guide](README.md) for examples and the [measurements](#measurements) for timing and allocation data.

## Mathematical formulation and problem classification

This is exact discrete sampling and permutation generation. For a uniform source word $X$ in $[0,B)$ with $B=2^{64}$, bounded draws must satisfy $P(Y=i)=1/n$ for $0\le i<n$. A length-$k$ ordered sample without replacement must give each valid tuple probability $(n-k)!/n!$. For weights $w_i$ and total $W$, a draw must have probability $w_i/W$. When the previous byte $j$ is excluded, the denominator becomes $W-w_j$.

Generation is synchronous. The caller owns the output buffers. A seeded generator or custom input serializes access to its stream. The package has no worker queue or background tasks.

## Literature review and algorithm selection

| Algorithm                                                                                                                                                                           | Expected time                                        | Auxiliary space      | Exactness                                | Failure modes                                                  |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------- | -------------------- | ---------------------------------------- | -------------------------------------------------------------- |
| [Lemire, 2019, _Fast Random Integer Generation in an Interval_, ACM TOMACS, Algorithm 5](https://arxiv.org/abs/1805.10941)                                                          | $O(1)$ per draw                                      | $O(1)$               | Full-width multiplication and rejection  | A nonprogressing custom source can stall                       |
| [Brackett-Rozinsky and Lemire, 2025, _Batched Ranged Random Integer Generation_, Software: Practice and Experience, Theorem 1 and Algorithms 2–4](https://doi.org/10.1002/spe.3369) | $O(k)$ per batch                                     | $O(1)$               | Joint acceptance preserves independence  | Product overflow or an incorrect tail threshold biases a tuple |
| [Bentley and Floyd, 1987, _A Sample of Brilliance_, Communications of the ACM](https://doi.org/10.1145/30401.315746)                                                                | $O(k^2)$ with a linear search, used through 16 draws | $O(1)$ beyond output | Distinct ordered indices                 | Linear duplicate searches scale poorly                         |
| [Draper and Saad, 2026, _Efficient Online Random Sampling via Randomness Recycling_, SODA](https://www.cs.cmu.edu/~fsaad/assets/papers/2026-DraperEtAl-SODA.pdf)                    | $O(n)$ per reader shuffle                            | $O(1)$               | Uniform state split and merge            | A short read can leave a partial permutation                   |
| [Vose, 1991, _A Linear Algorithm for Generating Random Numbers with a Given Distribution_, IEEE TSE](https://doi.org/10.1109/32.92917)                                              | $O(n)$ setup, $O(1)$ draws                           | $O(n)$ table         | Scale integer masses with up to 128 bits | Empty mass or a total above the 64-bit limit returns an error  |

For a product of bounds $P$, reject the whole batch when $(XP)\bmod B < B\bmod P$. Each accepted tuple has exactly $\lfloor B/P\rfloor$ preimages. For a single positive 64-bit bound the rejection probability is below one half. Batched shuffle choices cap the product at $2^{60}$, giving rejection probability below $1/16$. Power-of-two bounds use disjoint bit groups. Source quality and independence are assumptions.

## Numerical and hardware considerations

- Use [Go's integer reduction](https://github.com/golang/go/blob/go1.27.5/src/math/rand/v2/rand.go) as the scalar reference. The [Fisher–Yates overview](https://en.wikipedia.org/wiki/Fisher%E2%80%93Yates_shuffle) illustrates how biased choices affect the permutation.
- FP32 and FP64 output use the exact grids $j/2^{24}$ and $j/2^{53}$. Integers on these grids fit their respective significands. Finite, power-of-two scaling gives no rounding, underflow, cancellation or convergence tolerance to tune. No weight or bounded integer is converted to floating point.
- A full batch of six 64-bit results below 1,000 uses one accepted 8-byte word and 48 bytes of contiguous output. Its six widening multiplications form a dependency chain. The AMD64 disassembly shows `MULQ` for the reductions. The secure buffer holds up to 1 KiB on the stack and computes the required source-word count on refill. The timings include source generation, rank mapping and memory operations.
- [Go's secure reader](https://go.dev/src/crypto/rand/rand.go) uses [Windows ProcessPrng](https://learn.microsoft.com/en-us/windows/win32/seccng/processprng) on this machine. [MDN's Web Crypto reference](https://developer.mozilla.org/en-US/docs/Web/API/Crypto/getRandomValues) describes the browser backend, and [Cloudflare's discussion of Linux randomness](https://blog.cloudflare.com/ensuring-randomness-with-linuxs-random-number-generator) covers OS entropy on Linux. Only Windows timings are reported here.

## Implementation

- [Numeric fills](number.go) share one generic signed and unsigned implementation. A signed span is computed after widening both endpoints. For wide built-in draws the subtraction borrow determines whether the output index advances. A partial batch uses the rejection threshold for its actual length. Failure-capable custom inputs retain explicit rejection before a write. Fast FP32 fills extract two independent groups of 24 bits per 64-bit word.
- [Word generation](word.go) can draw directly from a large dictionary for fast and secure sources when the input is immutable or the output must move. To exclude repeats, it can compact up to two batches of independent draws and continue from the last accepted byte using exact conditional weights. A byte dictionary that might overlap the destination is counted or copied before writing.
- [Partial sampling](sampling.go) uses a dense replacement pool for partial samples longer than 16 indices when the population is at most 1,024 or the sample covers at least one quarter of the population. Samples of up to 16 indices use Floyd's method. Sparse samples of 17 to 256 elements use a 2 KiB stack table. Larger sparse draws through 65,535 positions can use a heap table of 16-bit positions. Excessive probing in the heap table switches to a Go map. Full samples reuse the destination.
- [Weighted draws](weighted.go) read an integer threshold and its alias from a single column. This layout follows the locality analysis in [Hübschle-Schneider and Sanders, _Parallel Weighted Random Sampling_, §10.1](https://arxiv.org/abs/1903.00227). The two fields share one allocation. Sixteen live tables with 4,096 outcomes retained 1,024.75 KiB in the heap profile.
- [Network generation](ip.go) writes fixed-width addresses. [Telecom formatting](telecom.go) uses digit pairs with precomputed Luhn contributions. The fast and secure IMEISV paths draw the reporting body, serial digits and software version jointly. [Registry generation](internal/ouigen/main.go) indexes the 126 exact organization names for 96 vendors once per selection. Each row uses one expected constant-time lookup. Sorting still depends on the number of matches.

## Measurements

These Windows 11 Pro measurements use Go 1.27.5 on an AMD Ryzen 9 7950X with 16 cores, 32 logical processors and about 63 GiB of visible RAM. The build uses `windows/amd64`, `GOAMD64=v1`, cgo enabled, the default GC settings and no explicit memory limit or PGO profile. Results depend on processor speed, system load and the input distribution.

### Single-worker operations

The table gives medians of eight 80 ms samples with `-cpu=1`. The source is fast unless specified. The caller supplies output buffers for fills, appends, samples and address generation. The construction rows include allocation.

| Operation                                              | Time per operation | Heap allocations |
| ------------------------------------------------------ | -----------------: | ---------------: |
| 256 independent bytes from a mixed 100,000-byte string |           464.8 ns |                0 |
| Same dictionary, no adjacent repeats                   |           633.4 ns |                0 |
| 256 alphanumeric bytes, no adjacent repeats            |           335.1 ns |                0 |
| 65 indices from 1,000,000                              |           283.9 ns |                0 |
| 512 indices from 1,024                                 |           1.060 µs |                0 |
| 4,096 indices from 16,384                              |           9.879 µs |                1 |
| 256-item slice shuffle                                 |           419.9 ns |                0 |
| Weighted draw, 256 outcomes                            |           5.127 ns |                0 |
| Weighted construction, 256 outcomes                    |           843.8 ns |                2 |
| 257 FP32 values                                        |           513.7 ns |                0 |
| 257 integers below 1,000                               |           293.5 ns |                0 |
| 257 integers below 10, secure                          |           322.9 ns |                0 |
| 257 integers below 1,000, secure                       |           444.6 ns |                0 |
| 256 integers below 1,000, ChaCha8 reader               |           505.6 ns |                0 |
| 257 integers below $2^{63}+1$                          |           2.117 µs |                0 |
| Same interval, seeded                                  |           1.758 µs |                0 |
| Same interval, secure                                  |           2.274 µs |                0 |
| Buffered IPv4 address                                  |           6.534 ns |                0 |
| Buffered IPv6 global address                           |           9.957 ns |                0 |
| Bluetooth private address, one cached key              |           25.44 ns |                0 |
| Bluetooth private address, two alternating keys        |           89.60 ns |                2 |
| Append IMEI                                            |           16.31 ns |                0 |
| Append IMEISV                                          |           14.12 ns |                0 |
| Registry selection, 4,096 synthetic rows               |           30.86 µs |              101 |

The first two rows use a fixed PCG-generated dictionary and a short output. A heavily skewed dictionary, possible buffer overlap or request close to the dictionary size has a different cost. The registry row measures selection alone. It excludes the download, CSV parsing and rendering.

### Mixed requests

Each request fills 256 unsigned integers below 1,000, samples 65 distinct indices out of one million, appends 32 alphanumeric bytes and an IMEI, and generates a buffered IPv6 global address. Workers reuse independent buffers and share a generator. `BenchmarkMixed` measures aggregate throughput without per-request timers. At one and sixteen workers it reports zero allocations per operation for the fast, seeded and secure sources.

The latency measurements use [QueryPerformanceCounter](https://learn.microsoft.com/en-us/windows/win32/sysinfo/acquiring-high-resolution-time-stamps) around each request. The table gives medians of four runs of 524,288 requests in a closed loop with `GOMAXPROCS=16`. Percentiles include lock waits and scheduling during a request. Timing includes instrumentation overhead.

| Source | Workers | Million requests/s | p50 (µs) | p99 (µs) | p99.9 (µs) |
| ------ | ------: | -----------------: | -------: | -------: | ---------: |
| Fast   |       1 |              1.437 |     0.70 |     0.80 |       1.30 |
| Fast   |      16 |             14.975 |     0.70 |     1.45 |       2.70 |
| Fast   |      64 |             17.734 |     0.70 |     1.20 |       1.55 |
| Seeded |       1 |              1.465 |     0.60 |     0.70 |       1.30 |
| Seeded |      16 |              1.210 |     0.80 |   213.10 |     380.65 |
| Seeded |      64 |              1.201 |     0.80 |   921.55 |   1,659.75 |

A shared seeded generator serializes access to its stream. Use different seeds per worker when the application permits separate streams. Short closed-loop runs do not establish an open-loop latency guarantee.

## Verification

The default suite exercises both packages on Windows AMD64 and 386, Linux AMD64 and emulated Linux ARM64. The race detector covers the Windows AMD64 suite and parallel benchmarks. Tests check exact interval partitions and rejection thresholds for short batches, ordered sample permutations, alias-table mass, dictionary weights, source failures, concurrent use and Luhn sums. They also cover invalid Bluetooth key lengths, overlapping input buffers, HTTP response close failures, invalid syntax tree line offsets and formatter write failures. The generated OUI table matches the live IEEE registry after line-ending normalization.

### Large populations

The `largemem` build tag enables an AMD64 and ARM64 stress test for a dense partial sample. It uses a population of $2^{32}+1$ and checks every one of $2^{30}+1$ output indices. A source word of one gives a high product of zero and a low product equal to the bound. Each draw therefore selects slot zero. Repeated replacement yields $0,2^{32},2^{32}-1,\ldots$, making truncation to 32 bits observable at the second draw.

The output and pool together require about 40 GiB of **virtual address space**. Linux can share untouched zero pages for this deterministic access pattern. The Docker memory controller reports a peak of about 8.1 GiB for the isolated test and 8.6 GiB for the complete run including compilation. Other patterns can touch much more memory. Run this test in an isolated 64-bit Linux environment with demand paging and a memory limit. The regular suite includes small samples around the word-width boundary and does not require the large allocation.

With `largemem`, the Linux AMD64 suite covers 100% of statements in both packages. Statement coverage describes execution of the instrumented code and does not prove correctness for all inputs.

## Reproduce

Run the following checks and benchmarks from the module root in PowerShell.

```powershell
go test -count=1 -shuffle=1973 ./...
go test -race -count=1 ./...
go vet ./...
go fix -diff ./...
staticcheck ./...
golangci-lint run --max-issues-per-linter=0 --max-same-issues=0 ./...

New-Item -ItemType Directory -Force .profiles/current | Out-Null
go test -c -o .profiles/current/randomizer.test.exe .
$bench = '^Benchmark(FillRange|FillFloat32|NumericBulk|HardwareRPAKeys|WordModes|WordDictionary|ShuffleSlice|SampleIndices|PartialSamples|WeightedConstruction|WeightedIndex|Telecom.*|NetworkIPIPv[46]Buffered)$'
& ./.profiles/current/randomizer.test.exe '-test.run=^$' "-test.bench=$bench" '-test.cpu=1' '-test.benchmem' '-test.benchtime=80ms' '-test.count=8' |
    Out-File .profiles/current/bench.txt -Encoding ascii
benchstat .profiles/current/bench.txt
go test -run '^$' -bench '^BenchmarkSelectOUIs$' -benchmem -benchtime=80ms -count=8 -cpu=1 ./internal/ouigen
go test -run '^$' -bench '^BenchmarkMixed$' -benchmem -benchtime=100ms -count=8 '-cpu=1,16' .
```

For the large test, use Docker Desktop in Linux container mode. The container runs with no external network access and a read-only source mount.

```powershell
docker run --rm --platform linux/amd64 --network none --cpus=8 --memory=18g --memory-swap=18g --mount "type=bind,source=$((Get-Location).ProviderPath),target=/src,readonly" -w /src -e CGO_ENABLED=0 -e GOMAXPROCS=8 golang:1.27.5-alpine go test -tags=largemem -shuffle=1973 -timeout=5m -count=1 -coverprofile=/tmp/all.out ./...
```
