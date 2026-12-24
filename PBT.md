# Property-based and fuzz tests

> Fleet rule: `.claude/rules/fleet/property-and-fuzz-testing.md`. Run: `make prop` (rapid, 1000 checks), `make fuzz-smoke` (every `Fuzz*`, 10s each).

## Fuzz targets (Go native fuzzing)

| Target | Package | Contract |
|---|---|---|
| `FuzzDecodeStrictAcceptsOnlyOneJSONValue` | `internal/adapters/inbound/a2a` | FuzzDecodeStrictAcceptsOnlyOneJSONValue: any bytes either decode or are rejected; an accepted document is one JSON value (trailing data, including a stray closing bracket, is never accepted), or empty (documented: an absent docume |
| `FuzzSkillArgs` | `internal/adapters/inbound/a2a` | FuzzSkillArgs: ANY argument bytes for the two read skills (and any unknown skill name's lookup) never panic and always get an answer: a result that only ever holds the two visible kettles (never the stub), or a 400/404/422 problem |
| `FuzzParseProductURI` | `internal/adapters/inbound/mcp` | FuzzParseProductURI: ANY resource URI never panics the parser; an accepted one carries the prefix and exactly one non-empty path segment, and its id re-escapes to a URI that parses back to the same id (Parse(String(x)) == x). |
| `FuzzSearchProductsToolArgs` | `internal/adapters/inbound/mcp` | FuzzSearchProductsToolArgs: ANY argument values for search_products return a tool result and never a protocol error or an internal-error: either a page that only ever lists the two visible kettles (never the stub), or a typed clie |
| `FuzzGetProductToolID` | `internal/adapters/inbound/mcp` | FuzzGetProductToolID: ANY identifier string given to get_product returns a tool result and never a protocol error or an internal-error: the seeded item for its exact id, otherwise not-found (over-long, NUL, unknown, and the stub t |
| `FuzzSearchProductsQuery` | `internal/adapters/inbound/http` | FuzzSearchProductsQuery: ANY raw query string on GET /products gets an answer from the contract (200, or a 400/404/422 problem) and never lists a stub. |
| `FuzzGetProductPath` | `internal/adapters/inbound/http` | FuzzGetProductPath: ANY path segment after /products/ gets an answer from the contract; the seeded item answers only to its exact id and the stub never does. |
| `FuzzDecodeCursor` | `internal/adapters/inbound/http/page` | FuzzDecodeCursor: any string is either rejected with ErrInvalidCursor or decodes to a position with a non-empty id that re-encodes to a cursor decoding to the same position. |
| `FuzzLimitAndCursorQuery` | `internal/adapters/inbound/http/page` | FuzzLimitAndCursorQuery: any raw query string never panics the query readers, and Limit only ever returns a value inside 1..MaxLimit. |
| `FuzzConsumersHandleEventData` | `internal/adapters/inbound/kafka` | FuzzConsumersHandleEventData drives the three real consumers over the real use cases (in-memory store, never-failing fakes) with a well-formed CloudEvents 1.0 envelope around ANY data payload: nothing panics and the outcome of eve |
| `FuzzConsumersHandleRawMessage` | `internal/adapters/inbound/kafka` | FuzzConsumersHandleRawMessage: any bytes on the topic never panic a consumer; the outcome is nil (skipped or applied) or, only for bytes that happen to be a CloudEvent of a handled type with unusable data, poison. |
| `FuzzValidID` | `internal/domain/shared` | FuzzValidID: ValidID never panics and agrees with the documented grammar on any string. |
| `FuzzDecodeCursor` | `internal/domain/search` | FuzzDecodeCursor: any string is either rejected with ErrBadCursor or decodes to a cursor with a non-empty id and a known mode that re-encodes to a cursor decoding to the same value. |
| `FuzzNewQuery` | `internal/domain/search` | FuzzNewQuery: NewQuery never panics, and an accepted query holds every invariant of the contract (bounded text and limit, known sort, non-negative ordered price range, cursor of this very search). |

## Properties (pgregory.net/rapid)

| Test | Package | Property |
|---|---|---|
| `TestCursorRoundTripProp` | `internal/adapters/inbound/http/page` | TestCursorRoundTripProp: Decode(Encode(p)) == p for every position with a non-empty id. |
| `TestPagesConcatenateToTheFullListProp` | `internal/adapters/inbound/http/page` | TestPagesConcatenateToTheFullListProp: walking a keyset-ordered collection page by page returns every row once, in order, never more than `limit` per page, and ends on a page without a cursor. |
| `TestLimitProp` | `internal/adapters/inbound/http/page` | TestLimitProp: Limit accepts exactly the integers 1..MaxLimit and rejects everything else. |
| `TestProjectionFollowsItsModelProp` | `internal/application/usecases` | TestProjectionFollowsItsModelProp runs random sequences of consumed facts (valid, stale, out of order, replayed under an event id already seen, and poison) through the real consumers over the in-memory store and compares every rea |
| `TestSearchPagesWalkTheWholeResultProp` | `internal/application/usecases` | TestSearchPagesWalkTheWholeResultProp: for any catalogue, text, filter, sort and page size, following the cursors yields exactly the rows of the unpaged answer, in the same order, each once, never more than the page size per page, |
| `TestAStubRowIsInvisibleToEveryReadProp` | `internal/application/usecases` | TestAStubRowIsInvisibleToEveryReadProp: whatever facts arrived for an item before CatalogItemCreated (any order), no read shows it; once the item master announces it, it is visible. |
| `TestValidIDMatchesItsDocumentedGrammarProp` | `internal/domain/shared` | TestValidIDMatchesItsDocumentedGrammarProp: ValidID accepts exactly 1..64 characters of A-Za-z0-9._:- starting with a letter or digit. Strings come from the id alphabet (both sides of the length and first-character rules) and from |
| `TestCursorRoundTripProp` | `internal/domain/search` | TestCursorRoundTripProp: Decode(Encode(c)) == c for every cursor with a non-empty id, a known mode and a finite rank. |
| `TestDecodeCursorRefusesWhatWasNeverIssuedProp` | `internal/domain/search` | TestDecodeCursorRefusesWhatWasNeverIssuedProp: a cursor without an id, or with a mode other than browse, fts or trgm, is ErrBadCursor even though it is well-formed base64 JSON. |
| `TestNewQueryAcceptsExactlyTheDocumentedInputsProp` | `internal/domain/search` | TestNewQueryAcceptsExactlyTheDocumentedInputsProp: NewQuery rejects an input for exactly the first rule it breaks (a ValidationError naming that field; a bad cursor also matches ErrInvalidCursor) and otherwise returns the normalis |
| `TestBandsPartitionTheNonNegativePricesProp` | `internal/domain/search` | TestBandsPartitionTheNonNegativePricesProp: Bands keeps the strictly ascending positive prefix of the edges and covers [0, inf) with contiguous half-open bands; BandOf puts every price in the band that contains it (a negative pric |
| `TestSimilarityProp` | `internal/domain/search` | TestSimilarityProp: the trigram similarity is symmetric, within [0,1], 1 for a text with itself (when it has a word), 0 when either side has no word; BestSimilarity never falls below the whole-title similarity and a title is Simil |
| `TestTokensAreLowerCaseWordsOfLettersAndDigitsProp` | `internal/domain/search` | TestTokensAreLowerCaseWordsOfLettersAndDigitsProp: every token is non-empty and holds only letters and digits. |
| `TestCoversAllProp` | `internal/domain/search` | TestCoversAllProp: a query is covered by the name it equals (when it has a word), an empty or word-less query is covered by nothing, and covering survives adding more words to the name. |
| `TestNewFacetsProp` | `internal/domain/search` | TestNewFacetsProp: the three facets come out in the documented order; categories are sorted by count descending then id; no bucket is empty; every count appears under its bucket; bands follow the band order; stock is true then fal |
| `TestFoldsKeepTheRowInsideItsContractProp` | `internal/domain/productview` | TestFoldsKeepTheRowInsideItsContractProp: any sequence of any facts (valid, invalid, stale, replayed) on one row: every refusal is ErrInvalidFact and changes nothing, Stale is exactly "unchanged", Applied is exactly "changed", a r |
| `TestAvailabilityFactsConvergeInAnyOrderProp` | `internal/domain/productview` | TestAvailabilityFactsConvergeInAnyOrderProp: availability facts with distinct asOf per listing leave every listing at the quantity of its newest fact whatever the delivery order (the per-listing monotonic guard). |
| `TestPriceFactsConvergeInAnyOrderProp` | `internal/domain/productview` | TestPriceFactsConvergeInAnyOrderProp: price changes (distinct versions) and withdrawals (any versions) leave the row at the highest version seen, withdrawn when a withdrawal carries that version (it wins a tie with a change), what |
| `TestContentFactsConvergeInAnyOrderProp` | `internal/domain/productview` | TestContentFactsConvergeInAnyOrderProp: publications (distinct revisions) and retirements of a named revision leave the row at the highest revision seen, RETIRED when a retirement names that revision (it wins a tie), carrying the  |
| `TestFoldsRefuseExactlyTheInvalidFactsProp` | `internal/domain/productview` | TestFoldsRefuseExactlyTheInvalidFactsProp: each fold accepts a fact iff it meets the documented field rules (title of 1..500 characters after trimming, three upper-case letters of currency, amounts and versions in range, valid ids |
| `TestNewKeepsEveryCategoryOrderedAndNavigableProp` | `internal/domain/categoryview` | TestNewKeepsEveryCategoryOrderedAndNavigableProp: any acyclic tree is accepted whatever the input order; Categories come back ordered by path then id with nothing lost, Get finds each, Names runs root to node, and Subtree is exact |
| `TestCountedRollsPurchasableCountsUpTheTreeProp` | `internal/domain/categoryview` | TestCountedRollsPurchasableCountsUpTheTreeProp: a category counts its own purchasable products plus those of every descendant, so the roots together count every product of the tree, and a category never counts less than a child. |
| `TestNewRefusesEveryBrokenTreeProp` | `internal/domain/categoryview` | TestNewRefusesEveryBrokenTreeProp: a bad version, a bad or duplicate id, an empty name, an unknown parent or a parent cycle (including a self parent) is an ErrInvalidFact, never a half-built view. |
| `TestReplaceIsGuardedByTheVersionProp` | `internal/domain/categoryview` | TestReplaceIsGuardedByTheVersionProp: a publication replaces the tree iff its version is strictly newer; an older or equal one is acknowledged without touching the view (even when its categories would be invalid), and a version be |
| `TestSuggestionsAreMatchesShallowestFirstProp` | `internal/domain/categoryview` | TestSuggestionsAreMatchesShallowestFirstProp: suggestions are matching categories only, at most limit of them (all when limit is not positive), ordered by depth. |
| `TestProductViewFollowsItsModelProp` (+ `...ModelPropCoverage`) | `internal/domain/productview` | Model-based (wave 2): any sequence of the ten folds (valid, stale, replayed and invalid facts) gives exactly the row, outcome and reads an independent model of the ADR 0003 guards predicts; a refusal is ErrInvalidFact and changes neither the row nor its receiver; every row survives Restore(Snapshot(v)). |
| `TestCategoryViewFollowsItsModelProp` (+ `...ModelPropCoverage`) | `internal/domain/categoryview` | Model-based (wave 2): any sequence of tree publications (newer, equal, older, invalid versions; valid and broken trees) leaves every read (version, ordered categories, Get, Names, Subtree, Counted) equal to the last accepted publication; Replace never alters the view it was given. |
| `TestProjectionModelPropCoverage` | `internal/application/usecases` | Generator coverage of `TestProjectionFollowsItsModelProp` (three rapid runs pooled): every fact accepted and refused, replay, poison, and every deep state reached. |

## Model-based coverage

Classes follow the fleet standard (`STANDARD.md` section 1): A stateful aggregate/entity with commands, B pure policy
or value object, C read model/projection, D untrusted-input decoder, E nothing to test. product-discovery owns no
aggregate (ADR 0002); its stateful types are projection rows that facts are folded into, guarded per source, so the two
row types are treated as class A (their folds are the commands) as well as C.

| Package | Class | Test(s) | Notes |
|---|---|---|---|
| `internal/domain/productview` | A + C | `TestProductViewFollowsItsModelProp` + `TestProductViewModelPropCoverage` (new); wave-1 `TestFoldsKeepTheRowInsideItsContractProp` and the three `...ConvergeInAnyOrderProp` replay properties kept | Ten commands (ItemCreated, ItemDiscontinued, ListingCreated, Availability, ListingState, ListingSnapshot, ContentPublished, ContentRetired, PriceChanged, PriceWithdrawn) plus an `advance` command that runs the next legal happy-path fact towards a purchasable row (same postconditions) and a gated discontinue (absorbing state). Illegal facts for every fold with a refusal: errors.Is ErrInvalidFact, outcome Stale, row and receiver unchanged. Invariant: row == model, IsStub/InStock/Searchable/HasPrice/Purchasable == model, `Restore(Snapshot(v)) == v`. Coverage: ok/stale/refused per command, every item/content/price state, discontinued stub, purchasable, suppressed and state-unknown listing. |
| `internal/domain/categoryview` | A + C | `TestCategoryViewFollowsItsModelProp` + `TestCategoryViewModelPropCoverage` (new); wave-1 tree properties kept | One command (Replace) drawn newer/equal/older/below 1, with valid or broken trees (bad id, empty name, unknown parent, duplicate id, self parent, two-node cycle). Every read compared with a plain-scan model; Replace must not alter its argument; replaying the current version is a no-op. |
| `internal/domain/search` | B + D | wave 1: query/cursor/bands/trigram/facets properties, `FuzzNewQuery`, `FuzzDecodeCursor` | Pure; no state. Covered well by wave 1; nothing added. |
| `internal/domain/shared` | B + D | wave 1: `TestValidIDMatchesItsDocumentedGrammarProp`, `FuzzValidID` | Pure; nothing added. |
| `internal/application/usecases` (Consumer + Queries) | service model | `TestProjectionFollowsItsModelProp` (wave 1, upgraded) + `TestProjectionModelPropCoverage` (new) | The three consumers over the in-memory store. Upgrade: a replayed CloudEvents id (the consumers' idempotency key) must return nil and add no inbox or projection row (the invariant then proves no row changed); coverage twin added. product-discovery publishes no CloudEvents (rule 3: dead letters only, in the Kafka adapter), so there is no published type/subject/count to model; poison facts must store nothing. |

All model tests use a harness struct with one method per action and `t.Repeat` (gocognit); the coverage twins run at
rapid's default 100 checks (as gremlins runs them) and were checked with `-count=300`/`-count=600` (0 misses). Each new
property was checked against hand mutations (`go test -overlay`, ten mutants, all killed and shrunk): a late
ListingCreated leaving the state unknown, availability moving a known listing's node, the refused-snapshot bug below,
a withdrawal keeping its amounts, a revision-less retire rewinding the revision, a late create reviving a discontinued
stub, an equal tree version replacing the tree, duplicate category ids accepted, a refused publication emptying the
view, and the inbox claim no longer deduping a replayed event id.

## Not covered, and why

- PostgreSQL adapters (SQL search, `pg_trgm`, the unit of work) and the Kafka run loop / topic wait: integration tests (testcontainers) cover them; the properties here run on the in-memory store, which the repo's contract tests keep in step with the SQL adapter.
- `cmd/rebuild` and the snapshot source clients (`adapters/outbound/sources`): example tests only; they fold through the same `productview` rules the properties above exercise.
- The REST surface is read-only, so there is no request-body decoder or `Idempotency-Key` to fuzz; the kit's `decodeStrict` (a2a) and page tests are wired. The MCP tools' arguments are schema-validated by the go-sdk before the handler runs (an SDK refusal is allowed by `FuzzSearchProductsToolArgs`); the handlers are fuzzed end to end over an in-memory client/server session.
- The Kafka consumer fuzz targets use the three real consumers over the in-memory store (never-failing fakes), so no retryable outcome is possible: every outcome must be `nil` or the classified poison (`ErrPoison`), and a poison message must store nothing. Transient failure and DLQ publishing are covered by the existing `consume_loop`/`deadletter` tests.
- The state-machine test uses listing ids that belong to exactly one item (see Observation O3) and one currency (`USD`).

## Findings

- a2a `decodeStrict` used `dec.More()` to reject trailing data; it is false before a closing bracket, so `{}}` and `{}]` were accepted as a skill request. Fixed (the second token must be EOF) in its own commit; `FuzzDecodeStrictAcceptsOnlyOneJSONValue` pins it. (product-discovery has no REST body decoder: the REST surface is read-only.)
- Wave 2: `productview.ApplyListingSnapshot` returned the half-folded row (the listing added, or its state set, by the state step) together with `ErrInvalidFact` when the availability step refused a fed snapshot with a negative quantity. Not visible: the rebuild rolls the unit of work back on that error, so nothing was stored. Fixed in its own commit (the refusal returns the receiver unchanged, as every other fold does); found by `TestProductViewFollowsItsModelProp`, shrunk case pinned in `TestRefusedSnapshotLeavesTheRowUnchanged`.

## Observations (behaviour kept as is; not changed by this PR)

- **O1: `productview.View.ApplyListingState` validates nothing.** It takes the listing id as given, so for an invalid id it returns a row that `Restore` then refuses (a stored listing must have a valid id). Unreachable today: `usecases.ApplyListingStateChanged` checks `shared.ValidID` first and the id must be in `ListingItemMap`; `ApplyListingSnapshot` validates before calling it. The fold property generates only valid ids for this one rule.
- **O2: an unmatched route answers chi's plain-text 404.** `GET /products/` (empty id) and any other path or method no route matches get chi's default `text/plain` "404 page not found" instead of an RFC 9457 `application/problem+json` (ADR 0008 says every error is a problem document). The router sets no `NotFound`/`MethodNotAllowed` handler. Changing it is a contract decision; `FuzzGetProductPath` skips the empty id for this reason and asserts problem+json for every routed answer.
- **O3: a listing id is owned by the first item that announces it.** `ListingItemMap.Put` keeps the first `listingId -> catalogItemId`. If a second item later announces the same listing id (`ListingCreated` / `ListingAvailabilityChanged`), that item's row also gets the listing, but `ListingSuppressed` / `ListingRestored` only ever reach the first item, so the second row's copy never changes state. Not reachable while producers keep listing ids unique per item (as the offer-availability contract implies); the model test keeps them unique.
- **O4: a revision-less retire (`ProductContentRetired` with revision 0) is order dependent by design.** It is "always applied", so a `Published(r)` after it revives the content while a `Published(r)` before it is retired; the convergence property therefore generates retirements with a named revision only, and the state-machine test covers revision 0 against the documented rule.

- cloudevents.Decode tolerates member order and numbers beyond float64 inside `data` (harness-template decision 0003): the SDK failed the envelope, dropped the members after `data` or cut `data` short, so a valid event was rejected as not-a-CloudEvent. `cloudevents_order_test.go` pins it.
