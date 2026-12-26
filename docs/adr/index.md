---
id: index
title: Architecture decision records
sidebar_label: ADR index
slug: /
sidebar_position: 0
---

# Architecture decision records

| ADR | Title | Status |
|---|---|---|
| [0001](./0001-product-discovery-bounded-context.md) | Product Discovery is a bounded context of the storefront domain | Accepted |
| [0002](./0002-product-discovery-assumptions.md) | Projections, no aggregates, and assumptions | Accepted (2026-10-25) |
| [0003](./0003-consumed-contracts-and-rebuild.md) | Consumed contracts, per-key guards and the snapshot rebuild | Accepted (2026-10-25) |
| [0004](./0004-cloudevents-envelope-and-type-catalogue.md) | CloudEvents envelope and type catalogue | Accepted (2026-10-25) |
| [0005](./0005-fleet-observability-standard.md) | Adopt the fleet observability standard (logs, metrics, traces) | Accepted (2026-10-26) |
| [0006](./0006-rebuild-as-default-off-helm-job.md) | The rebuild binary ships as an optional, default-off Helm Job | Accepted (2026-10-27) |
| [0007](./0007-a2a-inbound-adapter.md) | A2A inbound adapter | Accepted (2026-10-30) |
| [0008](./0008-adopt-the-fleet-rest-api-guideline.md) | Adopt the fleet REST API guideline | Accepted (2026-11-01) |
| [0009](./0009-read-only-mcp-server.md) | A read-only MCP server | Accepted (2026-11-14) |
| [0010](./0010-agent-authority-levels.md) | Agent authority levels on every MCP tool and A2A skill (AS-1) | Accepted (2026-12-06) |
| [0011](./0011-the-consumers-wait-for-their-topics-before-joining.md) | The consumers wait for their topics to exist before joining their groups (topic metadata poll per consumer, no upper bound, clean cancel; `/readyz` unchanged) | Accepted (2026-12-15); additive; leaves the readiness rule unchanged |
| [0012](./0012-fleet-observability-standard-v2.md) | Fleet observability standard v2 (every router, pool, outbound call, dead letter and tool) | Accepted (2026-12-25) |
