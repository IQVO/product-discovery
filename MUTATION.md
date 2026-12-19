# Mutation testing

> gremlins v0.6.0, settings in `.gremlins.yaml` (workers 1, timeout coefficient 30, thresholds `efficacy: 99`,
> `mutant-coverage: 99`, plain numbers: a quoted value is read as 0 and never gates). Run: `make mutation` (the PR
> gate, CI job `mutation-fast`), `make mutation-full` (weekly `mutation` job).

## What runs on every PR

`mutation-fast` and `make mutation` both loop `gremlins unleash` over every package under `internal/domain/` in turn
(`for pkg in ./internal/domain/*/`, `|| exit 1`, job timeout 30 minutes). That already includes both class-A packages of
the wave-2 model-based coverage (`productview`, `categoryview`, see PBT.md "Model-based coverage") plus the class-B
packages `search` and `shared`, and a new domain package is gated the moment it exists. The package list in ci.yml and
the Makefile is unchanged; the stale "one aggregate, ~1 min" row in HARNESS.md is corrected.

CI change: `ulimit -v 4000000` before gremlins in `mutation-fast`, `mutation` and the drift coverage-quality step. The
first CI run of this PR ended in "The operation was canceled" inside categoryview, right after gremlins reached the
`CONDITIONALS_NEGATION` mutant at `categoryview.go:137:17` (`if c.ParentID == ""` in `Names`): negated, the root-ward
walk becomes an endless `append`, which exhausted the runner VM before gremlins' timeout fired. develop's push run
50422767558 was also cancelled in the same step, at the 30-minute job timeout (its log is not retained, so the cause
there is inferred; the wave-1 PR run recorded the same mutant TIMED OUT). Under the cap the mutant dies with "out of
memory" and counts KILLED, so CI's categoryview count can be 21 killed where macOS (which refuses `ulimit -v`) reports
20 killed + 1 timed out. The Makefile target keeps no cap for that reason.

## Per package (measured 2026-12-19, `go clean -testcache` first, private GOCACHE, macOS arm64)

| Package | Before (origin/develop) | After (wave 2) | Gate |
|---|---|---|---|
| `internal/domain/categoryview` | 20 killed, 0 lived, 0 not covered, 1 timed out; efficacy 100.00%, coverage 100.00% | same (20/0/0, 1 timed out); 100.00% / 100.00% | pass |
| `internal/domain/productview` | 71 killed, 0 lived, 0 not covered; 100.00% / 100.00% | 71 killed, 0 lived, 0 not covered; 100.00% / 100.00% | pass |
| `internal/domain/search` | 88 killed, 0 lived, 0 not covered; 100.00% / 100.00% | same | pass |
| `internal/domain/shared` | 24 killed, 0 lived, 0 not covered; 100.00% / 100.00% | same | pass |

Every package already sat at 100/100, so the scores could not rise; the wave-2 model tests add independent killers
for the same mutants (gremlins runs them at rapid's default 100 checks, which is why the coverage twins are built to be
stable at that depth) and catch behaviour no gremlins operator generates (the ten hand mutants listed in PBT.md).

The one TIMED OUT mutant is `CONDITIONALS_NEGATION` at `categoryview.go:137:17` (`if c.ParentID == ""` in `Names`):
negated, the root-ward walk never ends, so the test binary hits gremlins' timeout. gremlins counts it in neither ratio;
it is detected, not surviving. No equivalent mutants.
