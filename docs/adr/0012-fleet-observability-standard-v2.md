# ADR 0012: Fleet observability standard v2

## Status

Accepted (2026-12-25). Extends [ADR 0005](./0005-fleet-observability-standard.md).

## Context

ADR 0005 gave every binary OTel setup, trace-correlated JSON logs, an HTTP chain on the REST and MCP routers,
consumer spans and one business counter. Gaps remained: the A2A router had no HTTP instrumentation at all, `/readyz`
was traced and measured, Postgres and the rebuild's upstream reads were invisible, the dead-letter publish had no
span, MCP tools had none, consumer failure lines carried no `trace_id`, and the chart did not set the environment.

## Decision

1. **One HTTP chain** (`internal/adapters/httpobs`, `UseObservability`) on all three routers: `RequestID`, otelchi,
   request-duration and active-request metrics, request log, `Recoverer`. `/healthz` and `/readyz` are excluded from
   all of them. The package replaces `adapters/inbound/requestlog`. `cmd/a2a` moves from a `net/http` mux to chi.
2. **Postgres**: every pool has the `otelpgx` tracer (statement text, never bound values) and `otelpgx.RecordStats`.
3. **Outbound HTTP**: the rebuild's source clients use `otelhttp.NewTransport`.
4. **Rebuild**: the job runs under one `rebuild run` span, so its queries and reads form one trace.
5. **Kafka**: a dead letter is one `<topic>.dlq publish` producer span, child of the failed consume span, and its
   `traceparent` header is that span's. The run loop logs a failure with the consume span's ids. The service publishes
   no events and has no outbox.
6. **Agent surfaces**: one span per MCP tool call (`mcp.tool <name>`) and A2A skill. Errors are recorded with fixed
   text only (the error slug or problem title), because details can echo client input.
7. **Chart**: every component renders `ENVIRONMENT` from the new `environment` value (with `otel.enabled`);
   `extraEnv` may no longer set it.

## Consequences

- A release that set `ENVIRONMENT` through `extraEnv` must move to `environment` (the render fails naming it).
- `cmd/a2a` now answers 405, not a JSON-RPC error, to a non-GET request on `/healthz`.
- Dead-lettered messages carry the dead-lettering span's `traceparent` instead of the publisher's.
- Dashboards and alerts stay in warehouse-infra and are not part of this decision.

## Redaction

Error text can quote payload and row values, so none of these sinks records it raw: `outbound/pgtrace` redacts otelpgx errors (SQLSTATE kept), `cloudevents.DataAs` and `Decode` name only the kind and field of a decode failure, and consumer logs, spans and `x-dlq-error` use `errdesc.Safe`.
