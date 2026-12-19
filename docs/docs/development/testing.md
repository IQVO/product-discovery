---
id: testing
title: Testing
sidebar_label: Testing
sidebar_position: 1
---

# Testing

The test pyramid as it is on this branch: a pure domain under a mutation gate, use cases and adapters with
unit and `httptest` tests, a godog suite over the real use cases, testcontainers integration tests against
real Postgres and Kafka, architecture fitness tests, and spec linting. Counts come from reading the test
files (`func Test...` per package); many tests are table-driven, so the number of cases is larger. Nothing on
this page is a captured run.

| Layer | Count / threshold | Command |
| --- | --- | --- |
| Unit, domain | 56 top-level test functions in 4 packages (`productview` 24, `search` 20, `categoryview` 10, `shared` 2) | `make test` |
| Unit, application | 23 in `internal/application/usecases` (6 files, including concurrency and metrics) | `make test` |
| Unit and httptest, adapters and binaries | `inbound/http` 19, `inbound/kafka` 32, `inbound/a2a` 20, `inbound/mcp` 21, `inbound/requestlog` 4, `kafka/cloudevents` 6, `outbound/kafka` 4, `outbound/memory` 1 (the repository contract), `outbound/sources` 7, `outbound/telemetry` 11, `bootretry` 6, `cmd/api` 16, `cmd/a2a` 14, `cmd/mcp` 15, `cmd/rebuild` 6 | `make test` |
| Coverage gate | 90 % over `./internal/domain/...,./internal/application/...` (`COVERAGE_THRESHOLD`) | `make coverage` |
| BDD (godog / Gherkin) | 8 feature files, **111 scenario definitions** (**179 executed** with the `Examples` rows expanded); strict mode | `make bdd` |
| Integration (testcontainers) | 9 tests behind `//go:build integration` in 10 files: `cmd/api` 3, `cmd/a2a` 1, `cmd/mcp` 1, `cmd/rebuild` 1, `inbound/kafka` 1, `outbound/postgres` 2 (plus one `TestMain` in each package that boots the shared container) | `make integration` |
| Contract | The repository contract suite (`internal/adapters/outbound/repocontract`) runs against the in-memory store and against real Postgres; Spectral lints both specs; no consumer-driven or schemathesis contract tests | `make test`, `make integration`, CI `api-lint` |
| Architecture fitness | 44 top-level test functions in `internal/architecture` (17 files); two skip here on purpose, see below | `make arch-test` |
| Mutation (gremlins) | efficacy 99, mutant coverage 99 (`.gremlins.yaml`); the file records a 100 % / 100 % measurement over every package of `internal/domain` | `make mutation`, `make mutation-full` |
| Evals | none: `EVALS.md` at the repository root is the harness template's note about agent evaluation on another service; it measures nothing in this repository | none |

## Make targets

Every target mirrors a CI job; the `Makefile` is the only definition of the coverage scope and the mutation
package list.

| Target | Runs | Notes |
| --- | --- | --- |
| `make help` | prints the target list | default target |
| `make build` | `go build ./...` | compiles the four binaries |
| `make vet` | `go vet ./...` | |
| `make fmt` / `make fmt-check` | `gofmt -w .` / fail when `gofmt -l .` is non-empty | |
| `make lint` | `golangci-lint run --allow-parallel-runners ./...` | pinned `v2.14.0`, config `.golangci.yml` |
| `make test` | `go test ./... -race` | unit, httptest and the godog suite (it is an ordinary `Test` function); no database needed |
| `make coverage` | `go test ./... -race -coverprofile=coverage.out -coverpkg=./internal/domain/...,./internal/application/...`, then the 90 % gate | the CI `test` job runs exactly this; a workflow that defined its own `-coverpkg` would fail the repository lint |
| `make arch-test` | `go test ./internal/architecture/... -v` | |
| `make bdd` | `go test ./... -run TestFeatures -v` | the godog suite, `internal/bdd/features_test.go` |
| `make integration` | `go test -tags=integration ./... -race -count=1` | needs only Docker; every test boots its own Postgres and Kafka; not part of `check` / `check-all` |
| `make mutation` | `gremlins unleash` on each directory of `./internal/domain/*/` (`productview`, `categoryview`, `search`, `shared`) | the fast, blocking gate; a new domain package is gated as soon as it exists |
| `make mutation-full` | `gremlins unleash ./internal/domain --workers 1 --timeout-coefficient 30` | the exhaustive scheduled run |
| `make vuln` | `govulncheck ./...` | |
| `make check` | `fmt-check vet build lint test` | what the pre-push hook runs (`lefthook.yml`) |
| `make check-all` | `check coverage arch-test bdd` | run before pushing |
| `make check-fast` | `fmt-check vet arch-test` plus `go test` of the packages changed against `HEAD` | the agent Stop hook |
| `make guide-lint` / `make harness-test` | `scripts/harness/guide_lint.py` / `scripts/harness/test_hook.py` | agent-guide checks, not product tests |

Run one package or one test:

```bash
go test ./internal/domain/productview -run TestPurchasable -v
go test ./internal/application/usecases -v
```

## Unit tests

- **Domain** (`productview`, `search`, `categoryview`, `shared`): pure, standard library only, no fixtures.
  They pin the fold rules and their per-source guards (listing `asOf`, content `revision`, price `version`),
  the stub-row behaviour, the `PurchasableRule`, query validation and the cursor, the price bands, the facet
  tallies, the trigram similarity and category-name matching, and the category tree checks (duplicate id,
  unknown parent, cycle, version guard).
- **Use cases** (`internal/application/usecases`): the consumer folds, the three queries and the rebuild run
  against the in-memory adapters, which are test doubles only: the shipped binaries never import them
  (`runtime_no_memory_fitness_test.go` enforces it). `concurrency_test.go` covers the retry on a
  serialization failure; `queries_metrics_test.go` the `served` / `empty` / `failed` counter.
- **HTTP adapter**: `httptest` over the real router (`products_test.go`, `search_test.go`,
  `readiness_test.go`, `telemetry_test.go`).
- **A2A adapter**: the Agent Card, the skill dispatch table, strict argument decoding and the parity of the
  skill answers with REST (`skills_test.go`, `card_test.go`, `cmd/a2a/router_test.go`).
- **Kafka consumers**: a fake `Reader` drives the run loop (`consume_loop_test.go`: retry, backoff sequence,
  dead letter after 5 attempts, no commit before success), plus `deadletter_test.go`, `dispatch_test.go`,
  `pipeline_test.go`, `tracing_test.go` and `topic_not_ready_test.go`.
- **Rebuild sources**: `sources_test.go` against `httptest` servers (paging, retries on 5xx, status
  handling).
- **Binaries**: environment parsing and boot errors (`cmd/api/main_test.go`, `cmd/a2a/bootconfig_test.go`,
  `cmd/rebuild/main_test.go`), shutdown behaviour, telemetry wiring.

## BDD (godog)

`features/*.feature` holds eight files: 111 `Scenario` and `Scenario Outline` definitions
(`git grep -c -E "^[[:space:]]*Scenario" -- features`), executed as 179 scenarios once the `Examples` rows
are expanded (`179 scenarios (179 passed)` from `go test ./internal/bdd -run TestFeatures -count=1 -v`).

| File | Definitions / executed | Covers |
| --- | --- | --- |
| `search.feature` | 8 / 8 | full-text, typo fallback, category suggestions, AND filters, subtree filter, facets over the whole result, cursor paging, validation failures |
| `folding.feature` | 6 / 6 | eleven kinds of fact make one purchasable product, facts before the item master stay invisible, a discontinued item, a suppressed listing, the per-listing guard, a redelivered event |
| `folding_wave2.feature` | 5 / 5 | the removal facts (retired content, withdrawn price, created listing), the bootstrap rebuild, a bad cursor and the platform endpoints |
| `categories.feature` | 4 / 4 | counts roll up, a rename shows at once, an older tree version is ignored, an empty list before the first tree |
| `fold_rules.feature` | 31 / 60 | the documented fold rules of item master, listings, price and content (version guards, boundaries, redelivery) |
| `read_rules.feature` | 31 / 54 | the read side: filters, price bounds, ranking, suggestions, typo fallback, ordering and paging, facets, categories |
| `rest_rules.feature` | 14 / 30 | the REST contract: `limit` and cursor errors, `unknown-query-parameter`, NUL, methods, problem shape, `ETag` and `If-None-Match` |
| `rebuild_rules.feature` | 12 / 12 | `RebuildProjections`: snapshots never rewind events, skipped rows, paged reads, a failing page and the re-run |

The four `*_rules.feature` files pin rules documented in the Product Discovery documentation, ADR 0002 and the
troubleshooting page. The runner is `internal/bdd/features_test.go` (`TestFeatures`,
godog `Paths: ../../features`, `Strict: true`). It wires the **real use cases over the in-memory store** and
reads through the real HTTP router, so the scenarios are fast and need no Docker.

## Integration (testcontainers)

Every file carries `//go:build integration` and boots its own containers (`internal/testing/pgtest`,
`internal/testing/kafkatest`); there is no `DATABASE_URL` or `KAFKA_BROKERS` gate and no skip.

| Test | Package | What it proves |
| --- | --- | --- |
| `TestRealWiringFoldsEventsFromThreeTopicsIntoOneSearchableProduct` | `cmd/api` | the real entry point on real Postgres and Kafka: events from the three topics fold into one searchable, purchasable product read back over REST |
| `TestRealWiringPoisonMessageGoesToTheDeadLetterTopic` | `cmd/api` | a message that can never be applied lands on `<topic>.dlq` and the consumer moves on |
| `TestRealWiringReadyzTurns503WhenKafkaStops` | `cmd/api` | `/readyz` follows the Kafka broker |
| `TestRealWiringAgentReadsPostgresOverTheWire` | `cmd/a2a` | the agent boots on real Postgres and answers both skills |
| `TestConsumersPickUpTopicCreatedAfterStart` | `inbound/kafka` | each of the three consumers started BEFORE its topic exists (broker with auto-creation off, group coordinator bootstrapped) picks the topic up once it appears ([ADR 0011](/docs/adr/0011-the-consumers-wait-for-their-topics-before-joining)) |
| `TestRebuildSeedsARealDatabaseAndIsRepeatable` | `cmd/rebuild` | the rebuild fills the projections from stub snapshot servers, and a second run is harmless |
| `TestPostgresHonoursTheRepositoryContract` | `outbound/postgres` | the shared repository contract (`repocontract.Run`) passes on Postgres exactly as on the in-memory store |
| `TestMigrationsGoUpDownUp` | `outbound/postgres` | the migration applies, reverts and applies again |

`make integration` and the CI `integration` job run the same command. Fitness tests fail the build if an
integration test gates on environment variables or hard-codes a broker address
(`TestPostgresIntegrationTestsUseTestcontainers`, `TestKafkaIntegrationTestsUseTestcontainers`).

## Mutation testing

`.gremlins.yaml` sets `workers: 1`, `timeout-coefficient: 30` and the thresholds `efficacy: 99` and
`mutant-coverage: 99`. gremlins fails when the measured value is less than or equal to the threshold, so a
threshold sits strictly below what the code achieves; the file records a 2026-10-25 measurement of 100 %
efficacy and 100 % mutator coverage over `productview`, `categoryview`, `search` and `shared`. Only the
domain is mutated, not use cases or adapters.

CI runs the fast loop on every push and pull request (`mutation-fast`, blocking) and the exhaustive
`./internal/domain` run on the weekly schedule and on manual dispatch (`mutation`); a failing scheduled run
opens or refreshes a `harness:red` issue (`scripts/harness/red_issue.py`).

## Model-based tests

`PBT.md` (section "Model-based coverage") classifies every domain package and lists its property tests, following
the fleet rule `.claude/rules/fleet/property-and-fuzz-testing.md`. The model-based rapid tests
(`TestProductViewFollowsItsModelProp`, `TestCategoryViewFollowsItsModelProp`, `TestProjectionFollowsItsModelProp`) each
run random event sequences against an independent model and check the resulting views and invariants, with a
`...ModelPropCoverage` twin that fails when an action never ran. `make prop` runs every property test at 1000 checks
per property (only the packages that import rapid). These tests are what `make mutation` and the `mutation-fast` job
(one gremlins run per `./internal/domain/*/` package, `MUTATION_FAST_PKG`) measure; `MUTATION.md` records the
per-package numbers.

## Architecture fitness tests

`internal/architecture` holds the dependency-direction rules (`TestHexagonalArchitecture`: domain depends on
nothing internal, application only on domain, inbound and outbound adapters never on each other, only `cmd`
wires every layer, `ports` holds only interfaces) and source-scanning sensors, among them:

| Test | Guards |
| --- | --- |
| `TestA2AAdapterDependencyRule`, `TestA2ASourcesStayReadOnly` | the A2A adapter depends inward only and never writes |
| `TestNoAuthMiddlewareReintroduced` | no auth middleware (fleet decision) |
| `TestCloudEventsOnly`, `TestNoEventEnvelopeToggleOrFlatEnvelope`, `TestEventCatalogueMatchesContract` | CloudEvents 1.0 only; the consumed type catalogue matches `apis/asyncapi.yaml` |
| `TestKafkaConsumerGroupNeverHardcodedInline`, `TestReplayConsumersSetCommitInterval`, `TestKafkaWritersSetRequiredAcks`, `TestKafkaWriterTopicNotSetTwice`, `TestDeadLetterCallsGuardCancellation` | consumer group from the environment, explicit commits, `RequireAll` acks, no double topic, cancellation-safe dead letters |
| `TestNoInOrgNetworkRoute` | outbound HTTP calls stay within `docs/network-ohs-allowlist.yaml` |
| `TestRuntimeBinaryHasNoInMemoryAdapters`, `TestNoGoFilesAtRepoRoot` | binaries never import the memory adapters; no Go file at the module root |
| `TestPostgresIntegrationTestsUseTestcontainers`, `TestKafkaIntegrationTestsUseTestcontainers` | integration tests start their own containers |

Each sensor that scans source also has a test that proves it can fail (`...SensorBites`,
`...SensorFailsOnBadFixtures`). Two tests skip on purpose because this service has neither: the MCP
optional-input sensor (`mcp_optional_inputs_test.go`, no `internal/adapters/inbound/mcp`) and the outbox
relay cap (`outbox_relay_cap_fitness_test.go`, no relay). `TestMCPAdapterDependencyRule` passes trivially
for the same reason.

```bash
make arch-test
```

## CI jobs

`.github/workflows/ci.yml` runs on push and pull request to `main` and `develop`, weekly on Monday 06:00 UTC
(mutation only) and on manual dispatch.

| Job | Runs | When |
| --- | --- | --- |
| `lint` | `golangci-lint` v2.14.0, `--timeout=5m` | always |
| `guide-lint` | `scripts/harness/guide_lint.py` and `test_hook.py`; advisory (`continue-on-error`) | always |
| `complexity` | golangci-lint with only `gocyclo,gocognit,cyclop,funlen,nestif` (gate 15) plus an informational gocyclo report | always |
| `file-length` | the `revive` file-length limit (at most 300 lines of code per production Go file, settings in `.golangci.yml`): blocking for the Go files a pull request into `develop` adds or touches; an informational report of the whole backlog otherwise | always |
| `test` | `go build`, `go vet`, then `make coverage` (90 % gate); uploads `coverage.out` | always |
| `bdd` | `go test ./... -run TestFeatures -v` | always |
| `integration` | `go test -tags=integration ./... -race -count=1` | always |
| `mutation-fast` | gremlins v0.6.0 on every `./internal/domain/*/` package; blocking | always |
| `mutation` | `gremlins unleash ./internal/domain --workers 1 --timeout-coefficient 30`, `harness:red` issue handling | schedule and dispatch only |
| `drift` | `deadcode -test ./...`, `go mod tidy -diff` and `scripts/coverage-quality.py` (high-coverage functions with a surviving mutant) written to the job summary; `harness:red` issue on a scheduled failure | schedule and dispatch only |
| `api-lint` | Spectral on `apis/openapi.yaml` (`.spectral.yaml`) and `apis/asyncapi.yaml` (`.spectral.asyncapi.yaml`), `--fail-severity=warn` | always |
| `vuln` | `govulncheck ./...` | always |
| `docs-api-drift` | `npm ci`, `npm run clean-api-docs` and `npm run gen-api-docs` in `docs/`, then fails when `docs/docs/api-reference/rest` differs from what is committed | always |
| `helm-lint` | `ct lint` and `helm lint` with `ci/default-values.yaml` and `ci/all-components-values.yaml` | pull requests only |
| `chart-tests` | every `charts/product-discovery/tests/*.sh` and `test_*.py` (`render_test.sh`, `test_service_selectors.py`); a test that prints `SKIP` fails the job | always |
| `arch-test` | `go test ./internal/architecture/... -v` | always |
| `trivy-scan` | builds the image locally (not pushed), uploads a Trivy SARIF report (CRITICAL/HIGH/MEDIUM) and fails on a CRITICAL or HIGH OS/library finding that has a fix | pull requests only |
| `docker-publish` | build and push `ghcr.io/iqvo/product-discovery`, cosign signature, SBOM; needs the jobs above | push to `main` only |
| `release` | tags the next patch version, retags the image, packages and pushes the Helm chart, creates the GitHub release | push to `main` only, after `docker-publish` |

Other workflows: `docs.yml` builds this site on pull requests (and deploys to GitHub Pages only on push to
`main`), `codeql.yml` runs CodeQL, `ai-review.yml` is an advisory review on pull requests. Jobs that show
*skipping* on a pull request into `develop` (`mutation`, `docker-publish`, `release`) are gated by their
`if:` conditions; that is expected.

`ci.yml` has no job that regenerates the REST reference and fails on a diff, so regenerate it yourself after
any change to `apis/openapi.yaml` (see below).

## Reproducing the docs build

```bash
cd docs
npm ci
npx tsc --noEmit -p .
npm run build
```

The build fails on a broken link (`onBrokenLinks` is `throw`). After a change to `apis/openapi.yaml` run
`npm run clean-api-docs` and `npm run gen-api-docs` to refresh `docs/docs/api-reference/rest/`. Mermaid
diagrams are checked with `scripts/validate-mermaid.cjs` of the warehouse-docs repository, because
`docusaurus build` alone never catches a broken diagram.
