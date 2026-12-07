# testdata/golden: the golden set

- `feed/`: the frozen test feed and its test key, `testdata/golden/feed/test.key`, which must never sign a real feed. `internal/testfeed` builds the signed feed from it.
- `layer1/<case>/`: the layer 1 cases that `TestGolden` runs. A case commits a `.git` folder as `dot-git`.
- `pipeline/osv/<case>/` and `pipeline/cvelist/<case>/`: conversion cases, each with an upstream `input.json`, the converter's `want.json` and a `why.txt`. A `cvelist` case may add a `releases.json`, the release dates that the conversion gets. The tests of `internal/osvjson` and `internal/source/cvelist` run them. `-update` rewrites every `want.json`, so check the diff. A `known-bug.txt` skips a case.
- `pipeline/sample/`: 184 public OSV records picked by shape from the pipeline's OSV cache, with a `why.txt`. `TestMeasureConvertedShards` measures the converted shards when `FLARE_MEASURE=1`.
