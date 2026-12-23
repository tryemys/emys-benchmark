# SVEC heap baseline (stage 1)

Source `3d9f2933285bd791920154da3fdf31ce1b2b4a4f`, Apple M5 Pro, darwin/arm64, Go 1.27.1, default GOFLAGS/GOEXPERIMENT except for the explicitly labelled SIMD microbenchmark. Five independent processes per Load fixture; OS caches not flushed. Time is the benchmark timer, RSS is the process high-water mark (`/usr/bin/time -l`); B/op is cumulative allocation, not retained heap.

| Fixture (768 dimensions) | Load median [min–max], ms | Median B/op | Median peak RSS, bytes |
|---|---:|---:|---:|
| sample-25k, 1 segment | 111.9 [111.8–121.4] | 95,014,944 | 100,253,696 |
| sample-255k-without-compaction, 244014 rows / 10 segments | 1132.6 [1128.4–1224.3] | 964,718,120 | 928,448,512 |
| sample-255k, 244014 rows / 1 segment | 1166.5 [1160.5–1260.0] | 982,127,672 | 938,852,352 |

Historical engine measurements, not results from the standalone suite. Package paths in the accompanying logs are abbreviated relative to the original source. Stale and partial scenarios use small deterministic in-memory fixtures. No cold-cache, Linux or mmap results are implied.
