# Emys Benchmarks

Standalone benchmarks using the public API of
[Emys v2.0.0-alpha.4](https://github.com/tryemys/emys/tree/v2.0.0-alpha.4).
The synthetic and offline smoke runs need only Go 1.25+ and the files in this
repository. Run commands from the checkout root on Linux or macOS.

| What to measure | Entry point | Model server |
|---|---|---|
| Lexical throughput and relevance across engines | [Quick start](#quick-start) | No |
| HNSW vs exhaustive cosine search | [Vector search](#cosine-vector-search) | No |
| Index construction and search on bundled vectors | [Offline smoke](#offline-smoke) | No |
| Wikipedia indexing, commits and text search | [Live indexing](#live-indexing-and-search) | Semantic modes |
| Document recall, latency and allocation | [Offline search](#run-search-benchmarks) | Only to generate the dataset |

## Quick start

Install Git and Go, then download dependencies and verify the build:

```sh
git clone https://github.com/tryemys/emys-benchmarks.git
cd emys-benchmarks
export GOWORK=off
go mod download
go build ./...
go test ./...
```

Compare Emys, Bleve and Bluge on deterministic synthetic data:

```sh
mkdir -p results/local
go run ./cmd/bench -engines=emys,bleve,bluge \
  -dataset=synthetic -synth-docs=5000 -synth-queries=500 \
  -concurrency=1 -persist=snapshot -k=10 -out=results/local/synthetic.json
go run ./cmd/aggregate results/local
```

For a larger baseline use 100,000 documents and 2,000 queries. Keep the
dataset, query count, concurrency, warmup and persistence fixed across runs.
`-out` writes JSON in addition to the summary table.
Keep lexical JSON files in a separate directory from other reports.
Use `go run ./cmd/bench -h` for all options.

### MS MARCO

For natural-language relevance, fetch `collection.tsv`, `queries.dev.small.tsv`
and `qrels.dev.small.tsv` with `curl`, `tar` and `awk`, or point
`-msmarco-dir` to an existing copy. The script downloads the full collection
even when the benchmark reads only a subset.

```sh
./scripts/fetch-msmarco.sh ./data/msmarco
go run ./cmd/bench -engines=emys,bleve,bluge \
  -dataset=msmarco -msmarco-dir=./data/msmarco \
  -max-docs=100000 -max-queries=2000 -concurrency=1 -k=10
```

### Wikipedia typed queries

Use a **pages/articles** XML dump, plain, gzip or bzip2. The benchmark caches
parsed documents, generated queries and exact relevance judgments. These
measure agreement with the benchmark's query semantics, not human relevance.

```sh
mkdir -p data/wiki
curl -fL https://dumps.wikimedia.org/simplewiki/latest/simplewiki-latest-pages-articles.xml.bz2 \
  -o data/wiki/simplewiki-latest-pages-articles.xml.bz2
go run ./cmd/bench -engines=emys,bleve,bluge -dataset=wiki-typed \
  -wiki-dump=data/wiki/simplewiki-latest-pages-articles.xml.bz2 \
  -wiki-cache-dir=data/wiki/wiki-typed-cache -max-docs=50000 \
  -typed-queries=200 -query-types=term,and-hh,and-hl,and-hr,or-hh,phrase,prefix \
  -concurrency=1 -k=10
```

`and-hr` intersects a frequent term with a rare one (document frequency ≥ 2).
Use `-query-types=and-hr -rare-pool=5000 -query-repeats=500` to isolate it.
Each engine builds once per run, so build metrics are shared by all query classes.

### Lexical settings and metrics

These options affect only Emys:

| Flag | Choices |
|---|---|
| `-index` | `slicedradix`, `hamt`, `flat` |
| `-scorer` | `none`, `bm25`, `tfidf` |
| `-lang` | `none`, `en`, `ru`, `multi`, `observability` (technical identifiers) |
| `-filter` | `none`, `bloom`, `cuckoo`, `ribbon` |
| `-persist` | `snapshot` (default), `segment`, `none` (RAM only) |

Higher docs/s and QPS mean greater throughput. Lower p50/p95/p99 mean
faster median and tail responses. When judgments are available, higher
Recall@k means more relevant documents retrieved, nDCG@k rewards ranking
them near the top, and MRR measures how early the first relevant hit appears.
`HEAP(MB)` and `HEAP_OBJS` are retained Go heap deltas after GC,
from before opening the engine to after commit and before warmup. They exclude
build peaks, mmap, native memory and filesystem cache. For memory comparisons
run each variant in a separate process. Compare disk usage only for
comparable persistence settings.

The suite runs synthetic data by default. Set `MSMARCO_DIR` to include
repeated runs, concurrency and corpus-size comparisons. Relative suite paths
resolve from the checkout root. Use a fresh `OUT_DIR` for each suite.

```sh
MSMARCO_DIR=./data/msmarco ./scripts/run-suite.sh
go run ./cmd/aggregate results/full
```

## Cosine vector search

Compare HNSW against exhaustive Float32 cosine search on held-out queries:

```sh
go run ./cmd/vector-search -datasets=clustered \
  -dimensions=32 -vectors=1000 -queries=20 -k=10 \
  -max-neighbors=8 -ef-construction=64 -ef-search=32,64 -build-seeds=1
```

Compare recall at the same `k`, then compare latency for similar recall.
Increasing `-ef-search` usually trades more work for better recall.

## Offline smoke

The bundled fixture has two documents and one query with exact results to
depth 2. Go runs tests from the package directory:

```sh
go test ./internal/semanticbench -run '^TestRecall$' -v \
  -bench '^Benchmark(Build|Search)$' -benchmem -benchtime=1x -cpu=1 \
  -args -dataset=testdata/wiki-v1 -max-results=2
```

Use this to check the pipeline. For performance comparisons, use a larger
fixed dataset and repeated measurements on the same hardware and Go version.

## Semantic document search

Use a Wikipedia **Abstracts** `.xml.gz` shard. For lexical indexing you only
need `WIKI`. Set it to an existing shard or download one:

```sh
mkdir -p data/wiki data/semantic work/semantic
WIKI="$PWD/data/wiki/enwiki-latest-abstract1.xml.gz"
test -s "$WIKI" || curl -fL https://dumps.wikimedia.org/enwiki/latest/enwiki-latest-abstract1.xml.gz -o "$WIKI"
QUERIES="$PWD/internal/semanticbench/testdata/wiki-queries-v1.txt"
DATA="$PWD/data/semantic/wiki-25k"
ART="$PWD/work/semantic/wiki-25k-f32-1seg"
```

### Connect to a model

For online runs, [start llama-server](https://github.com/tryemys/emys/blob/v2.0.0-alpha.4/integrations/llamacpp/README.md#starting-llama-server)
separately, either directly or in router mode. Weights stay on the server.
To [choose a model](https://github.com/tryemys/emys/blob/v2.0.0-alpha.4/integrations/llamacpp/README.md#choosing-a-model),
list the IDs using the Emys version pinned in `go.mod`:

```sh
URL="${LLAMA_URL:-http://127.0.0.1:8080}"
go run github.com/tryemys/emys/v2/integrations/llamacpp/cmd/emys-models -llama-url "$URL"
```

Use the **exact ID** in both commands below. Omit `-model` only when the
server lists a single model. An explicit `-model=` is invalid.

```sh
MODEL=bge-m3
DOCUMENT_PREFIX=''
QUERY_PREFIX=''
```

For models that require [instructions](https://github.com/tryemys/emys/blob/v2.0.0-alpha.4/integrations/llamacpp/README.md#model-configuration),
set both prefixes explicitly. For example, if the listed ID is
`nomic-embed-text-v1.5.f16`, use:

```sh
MODEL=nomic-embed-text-v1.5.f16
DOCUMENT_PREFIX='search_document: '
QUERY_PREFIX='search_query: '
```

Preserve the trailing spaces. Both flags default to empty; `-query-prefix=`
clears just the query prefix. When migrating from a YAML configuration, copy
`document_prefix` and `query_prefix` into these variables. Neither command
loads a profile or infers prefixes from the ID.

Emys discovers dimensions, context and revision from `GET /v1/models`.
If discovery reports missing metadata, check the listed fields in that
response and the llama-server build. The `meta:v1:` revision fingerprints
metadata, not weight contents. When changing weights, pooling or tokenization,
use a new alias and generate a fresh dataset in a new directory. Keep old
exports intact and compare only runs with the same model identity and exact
prefixes, including empty ones.

### Live indexing and search

```sh
run=$(mktemp -d)
go run ./cmd/semantic-live -mode=lexical -wiki="$WIKI" -limit=32
go run ./cmd/semantic-live -mode=both -wiki="$WIKI" -queries="$QUERIES" \
  -llama-url="$URL" -model="$MODEL" \
  -document-prefix="$DOCUMENT_PREFIX" -query-prefix="$QUERY_PREFIX" \
  -workers=2 -document-batch=32 -embed-batch=32 -limit=4096 -batch=2048 \
  -store="$run/store"
```

`lexical` builds an in-memory title/abstract index without a model.
`semantic` (default) and `both` use the server. Omit `-queries` for indexing
only or `-store` for RAM. Store and profile directories must be new.

- `-workers` controls concurrency; use 1 for reproducible ingestion order.
  `-document-batch` groups documents per worker; `-embed-batch` limits texts
  per request after splitting (0 means one document per call).
- `-limit=0 -batch=25000` indexes the full shard with 25k-document commits.
  Each commit adds a segment. Account for the segment limit (default 16).
  `-int8` changes the in-memory representation used during construction.
- `-compact=policy -merge-segments=12 -stale-rows=5000 -max-rebuild-rows=50000`
  selects one policy-based compaction pass.
  `-retain=N` enables final pruning after verification. `-profiles` writes
  `cpu.pprof`, `heap.pprof` and `allocs.pprof` around compaction.

Discovery runs before measurement. A probe may load weights into memory.
There is no separate warmup batch: the first working batch is measured.
Diagnostics go to stderr. The JSON report on stdout includes `Model` and
`Parameters` for semantic runs.

Check exit status and `Errors` first. JSON durations are nanoseconds, sizes
are bytes. `BatchTime` covers preparation, embedding and staging. `CommitTime`
includes durable publication. `IndexTime` includes intermediate pruning.
`DocumentEmbed` and `QueryEmbed` report calls, texts, bytes and latency.
Calls overlap across workers: do not sum them to estimate wall time.
`SearchTime` includes query embedding. For isolated search use `BenchmarkSearch`.

### Generate a dataset

For offline comparisons generate the vectors and exact top 100 documents
for each of the [256 queries](internal/semanticbench/testdata/wiki-queries-v1.txt)
once. Use a new destination. Keep the dataset hash fixed across variants.

```sh
go run ./cmd/semantic-dataset -wiki="$WIKI" -queries="$QUERIES" \
  -llama-url="$URL" -model="$MODEL" \
  -document-prefix="$DOCUMENT_PREFIX" -query-prefix="$QUERY_PREFIX" \
  -dataset="$DATA" -limit=25000 -depth=100
```

For a smoke test use `-limit=32 -depth=20`. The command records the resolved
model in `source.json`, checks it again before publication and prints the
dataset hash on success. A changed model aborts the export. Existing datasets,
including those with older revisions, and prepared artifacts can be used
offline without a model or dump.

### Prepare an index

For repeated runs build once into a new directory, then verify the artifact:

```sh
go run -buildvcs=true ./cmd/semantic-prepare -dataset="$DATA" -out="$ART" \
  -segments=1 -build-repr=float32 -m=16 -ef-construction=128 -seed=0
go test ./internal/semanticbench -run '^TestArtifact$' -count=1 -v -args -artifact="$ART"
```

### Run search benchmarks

Use **absolute paths** because Go runs tests from the package directory.
For a one-off temporary build replace `-artifact="$ART"` with
`-dataset="$DATA" -segments=1 -build-repr=float32`. Choose only one source.

```sh
go test ./internal/semanticbench -run '^TestRecall$' -count=1 -cpu=1 -timeout=45m -v -args \
  -artifact="$ART" -load-repr=float32 -max-results=20 -ef-search=96 -visit-limit=1000000
go test ./internal/semanticbench -run '^$' -bench '^BenchmarkSearch$' -benchmem \
  -benchtime=2560x -count=10 -cpu=1 -timeout=45m -args \
  -artifact="$ART" -load-repr=float32 -max-results=20 -ef-search=96 -visit-limit=1000000
```

- `-build-repr` selects graph construction; `-load-repr` selects Float32
  or Int8 scoring on the same graph. `-ef-search` applies per query vector
  and segment; `-visit-limit` applies across the request.
- `TestRecall` reports Recall@K, warm latency, counters and a result hash.
  K is `-max-results` and cannot exceed `-depth`. Missing hits count as misses.
  A passing test does not enforce a minimum recall. Add `-raw-queries` for details.
- `BenchmarkSearch` excludes preparation and warmup. `2560x` makes ten passes
  over 256 queries per sample. Compare `ns/op`, `B/op` and `allocs/op`.

### Build benchmarks

Measure construction from prepared vectors:

```sh
go test ./internal/semanticbench -run '^$' -bench '^BenchmarkBuild$' \
  -benchmem -benchtime=1x -cpu=1 -timeout=45m -args \
  -dataset="$DATA" -segments=1 -build-repr=float32
```

`B/op` is cumulative allocation per operation, not retained heap.
Measure peak RSS in separate processes with `/usr/bin/time -v` on Linux
(KiB) or `/usr/bin/time -l` on macOS (bytes).

## License

[MIT](LICENSE). External datasets and model weights have their own terms.
