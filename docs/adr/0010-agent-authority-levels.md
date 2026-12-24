# ADR 0010: Agent authority levels on every MCP tool and A2A skill (AS-1)

## Status

Accepted (2026-12-06). Applies the fleet Agentic Standard v2, AS-1 (`warehouse-docs`
`docs/architecture/agentic-standard.md` and `agentic-coordination.md`) to both agent surfaces of this context:
the A2A agent of [ADR 0007](./0007-a2a-inbound-adapter.md) and the MCP server of
[ADR 0009](./0009-read-only-mcp-server.md).

## Context

AS-1 asks every agent-facing operation of the fleet to declare how much authority it exercises, so that the fleet
capability graph (`warehouse-docs` `docs/architecture/agent-capability-graph.json`) and the orchestrators can tell a
read from a recommendation from a write without reading the code. The ladder is:

| Level | Meaning |
|---|---|
| L1 | read: returns facts and changes nothing |
| L2 | read-only recommendation or proposal: computes an answer the caller may act on, raises no event, changes nothing (`readOnlyHint` true) |
| L3 | write: changes state; the caller is accountable and supplies an idempotency key |
| L4 | write inside an envelope a context ADR grants; no such ADR exists here |

The MCP server already declared its level: [ADR 0009](./0009-read-only-mcp-server.md) registered both tools with
`_meta` `com.warehouse/authority` = `L1`, pinned by the registry golden
(`internal/adapters/inbound/mcp/testdata/tool_registry.golden.json`), the runtime `tools/list` test
(`TestStateless_ToolsListCarriesAuthorityMeta`) and the fleet static sensor
(`internal/architecture/mcp_authority_fitness_test.go`). The A2A Agent Card did not: its two skills carried only
the `read` tag, so the capability graph listed `search_products` and `get_product` as `unclassified`.

## Decision

**Every A2A skill declares exactly one authority level as an `authority:L<n>` tag on the Agent Card**, beside the
existing `read` tag; every MCP tool keeps declaring it as `_meta` `com.warehouse/authority`. Both surfaces of this
context are read-only (ADR 0007, ADR 0009), so every operation is L1:

| Surface | Operation | Level | Backing use case | Why |
|---|---|---|---|---|
| A2A skill | `search_products` | L1 | `Queries.SearchProducts` | a pure read of the catalogue projection (hits, facets, category suggestions); persists nothing, raises no event |
| A2A skill | `get_product` | L1 | `Queries.GetProduct` | a pure read of one product page view; persists nothing, raises no event |
| MCP tool | `search_products` | L1 (unchanged) | `Queries.SearchProducts` | same read as the A2A skill; `readOnlyHint` true |
| MCP tool | `get_product` | L1 (unchanged) | `Queries.GetProduct` | same read as the A2A skill; `readOnlyHint` true |

There is no L2, L3 or L4 operation. `search_products` ranks and filters, and its `categorySuggestions` name
categories that match a product-type query, but that is the answer to the query the caller asked (a deterministic
read of the projection), not a proposal for a state change the caller is invited to carry out, so it is L1, not L2.
No surface is widened or narrowed: the skills, tools, arguments and answers are unchanged.

**Sensors.** `internal/adapters/inbound/a2a/authority_test.go` asserts that every card skill carries exactly one
valid `authority:<L>` tag (L1 to L4), that a skill tagged `write` is L3 (L4 is refused: no ADR grants it) and a read
skill is L1 or L2, and pins each skill's level; a table test proves the sensor fails on a missing, duplicated,
unknown, lower-case or mismatched level. The MCP side keeps its existing sensors (golden, runtime `tools/list`,
static fitness function).

## Consequences

- The fleet capability graph classifies all four operations of this context as L1 once the catalogue is
  regenerated; nothing here is `unclassified`.
- A future write skill or tool must be tagged L3 (with the `write` tag on A2A and `readOnlyHint` false on MCP) and
  needs its own ADR first: ADR 0007 and ADR 0009 keep both surfaces read-only, and their fitness functions refuse a
  write use case.
- A future recommendation (for example a "similar products" proposal) is L2 and must stay read-only.
- The tag is additive on the Agent Card: clients that ignore unknown tags are unaffected.
