# Graph evaluation v1

Use this benchmark to compare retrieval and change-impact results against the same Git history. The [versioned corpus](v1.json) defines the input records, branches, questions, and expected answers. The two proposals fork from the same base. One adds a cache, while the other switches to a hosted provider. A shared record ID has different content on each branch. Supporting and challenging citations point to different passages of the same source.

## Run it

From the project root, run the correctness gate, then measure performance separately.

```sh
go test ./cmd/df -run 'TestGraph(Evaluation|ScanComparison)V1$' -v -count=1
go test ./cmd/df -run '^$' -bench '^BenchmarkGraph(Traversal|LoadSnapshot|Queries)$' -benchmem -benchtime=300ms -count=5 -cpu=1
```

The gate builds the local CLI and creates disposable repositories. Each query runs in a new process against both the fixture and a separate clone. To score another trusted executable with the same `context` and `impact` JSON interfaces, set `DF_EVAL_BINARY` to its absolute path and run `TestGraphEvaluationV1`. The timing benchmarks exercise this checkout’s Go implementation.

## Correctness gates and results

The v1 thresholds require precision and recall of 1.0, zero revision or provenance mismatches, and byte-identical answers after a clean clone. The six context cases include zero depth, a depth boundary, contradictory evidence, and a disconnected source. Four impact cases cover an added, removed, modified, and unchanged source or requirement. Each affected record must identify the expected changed record, distance, and dependency link.

| Scored answers across cases | Correct | Unexpected | Missing |
| --- | ---: | ---: | ---: |
| Retrieved records | 19 | 0 | 0 |
| Typed edges, including passage locators | 16 | 0 | 0 |
| Supporting and challenging citations (subset of edges) | 7 | 0 | 0 |
| Affected records across both sides of each change | 12 | 0 | 0 |

All ten answers reproduced in the clean clone. Every returned record version and Git locator matched its revision. As a negative control, a candidate with three altered citation passages and three wrong versions of a source still returned every expected ID. The gate rejected it with citation precision and recall of 4/7 and three revision mismatches.

## Performance baseline

Medians of five samples on Linux/amd64, Intel Core i9-14900F, Go 1.26.11, `-cpu=1`. Times are observations for this machine. A traversal starts with parsed records and includes construction of any in-memory graph. The comparison implementation scans the same records once per depth. Both must return identical records and typed edges in the same order.

| Outgoing traversal | Gonum per query | Go scan per query | Go heap bytes allocated per query, Gonum / scan |
| --- | ---: | ---: | ---: |
| Offline proposal, 8 records, depth 2 | 8.85 µs | 2.20 µs | 17,096 / 4,576 |
| Binary tree, 2,047 records, depth 5 | 2.30 ms | 0.106 ms | 4,566,341 / 67,584 |

On the offline proposal, loading and validating one Git snapshot took **21.40 ms**. The full `context` handler, including Git subprocesses and JSON encoding, took **22.36 ms** and emitted 3,228 bytes. The two-revision `impact` handler took **46.50 ms** and emitted 2,390 bytes. Handler timing excludes CLI process startup. Allocated bytes measure cumulative Go heap allocation in the traversal and do not measure peak system memory.

The scan was faster for these outgoing queries. Git snapshot loading accounted for most of the measured context time, which led to the comparison below. Persistent storage, long-lived repeated queries, model token use, and human ratings of design quality require separate workloads.

## Batched Git reads

The original loader started one Git process per governed file after listing the tree. The new loader sends the object IDs to a single `git cat-file --batch --buffer` process and consumes the raw blobs in tree order. Git replacement objects stay disabled for both the listing and the reads. [Git batch output format](https://git-scm.com/docs/git-cat-file#_batch_output)

The following are fresh before-and-after medians on the same machine, using the v1 corpus and the five-sample command above. The baseline is merge commit `4d02e1f`.

| Operation | Per-file Git reads | Batched Git reads | Speedup |
| --- | ---: | ---: | ---: |
| Load and validate the offline snapshot | 21.34 ms | 5.15 ms | 4.1× |
| Build the context packet | 24.00 ms | 7.52 ms | 3.2× |
| Report impact across two revisions | 50.66 ms | 19.74 ms | 2.6× |

A separate fixture contained 255 requirements and a decision that referenced one of them. Five alternating measurements of the depth-one context command, including CLI startup, gave medians of 528.33 ms and 17.49 ms. Both binaries produced byte-identical validation, context, impact, review manifest, and handoff output. The new binary verified a fixture signature over the old binary’s manifest. All ten v1 correctness and clean-clone checks passed.
