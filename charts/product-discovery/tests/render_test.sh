#!/usr/bin/env bash
# Chart render assertions for product-discovery: Postgres and Kafka are the only
# runtime, so the mandatory configuration has no silent default, no *_MODE is
# ever rendered, the consumer group ids are stable chart values, the pod is
# hardened and has room to shut down, and the env BOTH binaries read is the env
# the chart renders (cmd/api -> the Deployment, cmd/rebuild -> the default-off
# Job), the default-off, READ-ONLY A2A agent (cmd/a2a, ADR 0007) renders the env
# cmd/a2a reads and nothing of the Kafka/consumer side, and so does the
# default-off, READ-ONLY MCP server (cmd/mcp, ADR 0009) for the env cmd/mcp reads.
# Run: bash charts/product-discovery/tests/render_test.sh   (needs helm)
set -euo pipefail

chart_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
repo_dir="$(cd "$chart_dir/../.." && pwd)"
release=product-discovery
# Dummy values, no password: the chart refuses to render without a database
# source, Kafka brokers and the three consumer groups. None is ever dialled.
groups=(offerAvailabilityConsumerGroup:product-discovery-offer-availability
  productContentConsumerGroup:product-discovery-product-content
  pricingConsumerGroup:product-discovery-pricing)
base=(--set database.url=postgres://u@example.invalid:5432/db
  --set kafka.brokers=kafka.example.invalid:9092)
for g in "${groups[@]}"; do base+=(--set "config.${g%%:*}=${g#*:}"); done
# Every optional value set, so every env var cmd/api can read is rendered and
# the rebuild Job renders with its three source URLs.
everything=(--set 'config.priceBandEdges=2500\,5000\,10000\,25000'
  --set config.shutdownDrainDelay=5s
  --set database.migrationsUrl=postgres://u@example.invalid:5432/direct
  --set autoscaling.api.enabled=true --set ingress.enabled=true --set gatewayApi.enabled=true
  --set rebuild.enabled=true
  --set rebuild.sources.offerAvailabilityUrl=http://offer-availability.example.invalid
  --set rebuild.sources.pricingUrl=http://pricing.example.invalid
  --set rebuild.sources.productContentUrl=http://product-content.example.invalid)

fail() { echo "FAIL: $*" >&2; exit 1; }
command -v helm >/dev/null || fail "helm is not installed"

configmap="$(helm template "$release" "$chart_dir" "${base[@]}" --show-only templates/configmap.yaml)"
api_deployment="$(helm template "$release" "$chart_dir" "${base[@]}" --show-only templates/deployment.yaml)"
configmap_name="$(awk '/^  name:/ {print $2; exit}' <<<"$configmap")"
[[ -n "$configmap_name" ]] || fail "could not read the ConfigMap name"

# Every non-secret config value is rendered into the chart ConfigMap, and the
# api Deployment -- the only always-on workload -- must mount it with envFrom,
# or a value that is only in the ConfigMap silently does nothing.
grep -A3 'envFrom:' <<<"$api_deployment" | grep -q 'configMapRef:' \
  || fail "api Deployment does not mount the ConfigMap via envFrom"
grep -A3 'envFrom:' <<<"$api_deployment" | grep -q "name: $configmap_name" \
  || fail "api Deployment envFrom does not reference ConfigMap $configmap_name"
grep -q 'checksum/config:' <<<"$api_deployment" || fail "the pods must roll when the ConfigMap changes (checksum/config)"

# A tuned config.* value reaches the ConfigMap the api mounts and the container env.
tuned="$(helm template "$release" "$chart_dir" "${base[@]}" --set 'config.priceBandEdges=1000\,2000' \
  --set config.shutdownDrainDelay=7s --show-only templates/configmap.yaml)"
grep -q 'PRICE_BAND_EDGES: "1000,2000"' <<<"$tuned" || fail "config.priceBandEdges is not rendered into the ConfigMap"
grep -q 'SHUTDOWN_DRAIN_DELAY: "7s"' <<<"$tuned" || fail "config.shutdownDrainDelay is not rendered into the ConfigMap"
zero_drain="$(helm template "$release" "$chart_dir" "${base[@]}" --set config.shutdownDrainDelay=0 --show-only templates/configmap.yaml)"
grep -q 'SHUTDOWN_DRAIN_DELAY: "0"' <<<"$zero_drain" || fail "config.shutdownDrainDelay=0 is not rendered"

# Chart vs binary: every env var cmd/api reads must be rendered into the
# Deployment when every optional value is set. The names come from the
# binary's own os.Getenv / getenv("...") / env("...") literals and from the
# consumer spec table's *_CONSUMER_GROUP literals (read through a variable),
# so a new variable in cmd/api fails this test until the chart renders it.
api_binary_env() {
  {
    grep -ohE '(Getenv|getenv|env)\("[A-Z][A-Z0-9_]*"' "$repo_dir"/cmd/api/*.go --exclude='*_test.go' | sed -E 's/.*\("//; s/"$//'
    grep -ohE '"[A-Z][A-Z0-9_]*_CONSUMER_GROUP"' "$repo_dir"/cmd/api/*.go --exclude='*_test.go' | tr -d '"'
  } | sort -u
}
# cmd/rebuild reads its eight variables through a requiredEnv table of quoted
# all-caps literals, not through getenv calls; the scan reads that table.
rebuild_binary_env() {
  grep -ohE '"[A-Z][A-Z0-9_]{2,}"' "$repo_dir"/cmd/rebuild/*.go --exclude='*_test.go' | tr -d '"' | sort -u
}
# Word splitting is safe: the names are [A-Z0-9_] only (bash 3.2 has no mapfile).
# shellcheck disable=SC2207
api_vars=($(api_binary_env))
(( ${#api_vars[@]} >= 10 )) || fail "found only ${#api_vars[@]} env names in cmd/api; the scan is looking in the wrong place"
# shellcheck disable=SC2207
rebuild_vars=($(rebuild_binary_env))
(( ${#rebuild_vars[@]} == 8 )) || fail "found ${#rebuild_vars[@]} env names in cmd/rebuild, want 8; the scan is looking in the wrong place"
full_deployment="$(helm template "$release" "$chart_dir" "${base[@]}" "${everything[@]}" --show-only templates/deployment.yaml)"
for var in "${api_vars[@]}" DATABASE_URL MIGRATIONS_DATABASE_URL KAFKA_BROKERS \
  OFFER_AVAILABILITY_CONSUMER_GROUP PRODUCT_CONTENT_CONSUMER_GROUP PRICING_CONSUMER_GROUP \
  HTTP_ADDR LOG_LEVEL PRICE_BAND_EDGES SHUTDOWN_DRAIN_DELAY; do
  grep -q "name: $var\$" <<<"$full_deployment" || fail "the api Deployment does not render $var, which cmd/api reads"
done
full_job="$(helm template "$release" "$chart_dir" "${base[@]}" "${everything[@]}" --show-only templates/rebuild-job.yaml)"
grep -q '^kind: Job$' <<<"$full_job" || fail "rebuild.enabled=true must render the rebuild Job"
grep -q 'command: \["/app/rebuild"\]' <<<"$full_job" || fail "the rebuild Job must run /app/rebuild"
for var in "${rebuild_vars[@]}" DATABASE_URL OFFER_AVAILABILITY_URL PRICING_URL PRODUCT_CONTENT_URL LOG_LEVEL; do
  grep -q "name: $var\$" <<<"$full_job" || fail "the rebuild Job does not render $var, which cmd/rebuild reads"
done
if grep -q 'name: KAFKA_BROKERS$' <<<"$full_job"; then fail "the rebuild Job needs no Kafka: KAFKA_BROKERS must not be rendered"; fi

# Every key the ConfigMap renders is a variable cmd/api reads (no dead keys),
# and the ConfigMap never carries a DSN.
full_configmap="$(helm template "$release" "$chart_dir" "${base[@]}" "${everything[@]}" --show-only templates/configmap.yaml)"
api_known=" ${api_vars[*]} "
while read -r key; do
  [[ "$api_known" == *" $key "* ]] || fail "ConfigMap key $key is read by no binary"
done < <(awk '/^data:/ {d=1; next} d && /^  [A-Z]/ {sub(/:.*/, ""); sub(/^  /, ""); print}' <<<"$full_configmap")
if grep -qE '^  (MIGRATIONS_)?DATABASE_URL:' <<<"$full_configmap"; then fail "a DSN must never land in the ConfigMap"; fi

# The mandatory configuration is rendered from values.
env_value() { # env_value <rendered> <NAME>
  grep -A1 "name: $2\$" <<<"$1" | grep -m1 'value:' | sed -E 's/.*value: "?//; s/"$//'
}
[[ "$(env_value "$api_deployment" KAFKA_BROKERS)" == "kafka.example.invalid:9092" ]] || fail "KAFKA_BROKERS is not rendered from kafka.brokers"
grep -q '^  KAFKA_BROKERS: "kafka.example.invalid:9092"' <<<"$configmap" || fail "the ConfigMap does not carry KAFKA_BROKERS"
for kv in 'OFFER_AVAILABILITY_CONSUMER_GROUP=product-discovery-offer-availability' \
  'PRODUCT_CONTENT_CONSUMER_GROUP=product-discovery-product-content' \
  'PRICING_CONSUMER_GROUP=product-discovery-pricing'; do
  [[ "$(env_value "$api_deployment" "${kv%%=*}")" == "${kv#*=}" ]] || fail "the api Deployment does not render $kv"
  grep -q "^  ${kv%%=*}: \"${kv#*=}\"" <<<"$configmap" || fail "the ConfigMap does not carry $kv"
done
# The group ids are stable: they do not change with the release name and are
# never derived from the pod name or the release.
other="$(helm template another-release "$chart_dir" "${base[@]}" --show-only templates/deployment.yaml)"
for kv in 'OFFER_AVAILABILITY_CONSUMER_GROUP=product-discovery-offer-availability' \
  'PRODUCT_CONTENT_CONSUMER_GROUP=product-discovery-product-content' \
  'PRICING_CONSUMER_GROUP=product-discovery-pricing'; do
  [[ "$(env_value "$other" "${kv%%=*}")" == "${kv#*=}" ]] || fail "${kv%%=*} must not depend on the release name"
done
if grep -E 'name: [A-Z_]*CONSUMER_GROUP$' -A3 <<<"$api_deployment" | grep -qE 'fieldRef|metadata.name|HOSTNAME'; then
  fail "a consumer group id must never come from the pod name"
fi

# DATABASE_URL comes from a Secret; MIGRATIONS_DATABASE_URL is optional.
grep -A4 'name: DATABASE_URL$' <<<"$api_deployment" | grep -q 'secretKeyRef:' || fail "DATABASE_URL must come from a Secret (secretKeyRef)"
grep -A6 'name: MIGRATIONS_DATABASE_URL$' <<<"$api_deployment" | grep -q 'secretKeyRef:' || fail "MIGRATIONS_DATABASE_URL must come from a Secret (secretKeyRef)"
grep -A6 'name: MIGRATIONS_DATABASE_URL$' <<<"$api_deployment" | grep -q 'optional: true' || fail "MIGRATIONS_DATABASE_URL must be optional: true"
grep -A6 'name: MIGRATIONS_DATABASE_URL$' <<<"$api_deployment" | grep -q 'key: MIGRATIONS_DATABASE_URL' \
  || fail "MIGRATIONS_DATABASE_URL must read database.migrationsExistingSecretKey"
existing="$(helm template "$release" "$chart_dir" --set database.existingSecret=my-db "${base[@]:2}" --show-only templates/deployment.yaml)"
grep -A4 'name: DATABASE_URL$' <<<"$existing" | grep -q 'name: my-db' || fail "database.existingSecret must be the DATABASE_URL Secret"
no_secret="$(helm template "$release" "$chart_dir" --set database.existingSecret=my-db "${base[@]:2}")"
if grep -q 'kind: Secret' <<<"$no_secret"; then fail "no Secret may be created when database.existingSecret is set"; fi
helm template "$release" "$chart_dir" "${base[@]}" "${everything[@]}" | grep -q 'kind: Secret' || fail "database.url must create the Secret"
# The rebuild Job reads DATABASE_URL from the same Secret.
grep -A4 'name: DATABASE_URL$' <<<"$full_job" | grep -q 'secretKeyRef:' || fail "the rebuild Job's DATABASE_URL must come from a Secret"

# Pod hardening, probes, the image tag and shutdown room.
for want in 'runAsNonRoot: true' 'readOnlyRootFilesystem: true' 'allowPrivilegeEscalation: false' 'type: RuntimeDefault' 'path: /healthz' 'path: /readyz'; do
  grep -q -- "$want" <<<"$api_deployment" || fail "the api Deployment lacks '$want'"
done
grep -A2 'drop:' <<<"$api_deployment" | grep -q 'ALL' || fail "the api container must drop ALL capabilities"
grep -A3 'livenessProbe:' <<<"$api_deployment" | grep -q '/healthz' || fail "livenessProbe must be /healthz"
grep -A3 'readinessProbe:' <<<"$api_deployment" | grep -q '/readyz' || fail "readinessProbe must be /readyz"
grep -q 'image: "warehouse/product-discovery:v0.1.0"' <<<"$api_deployment" \
  || fail "an empty image.tag must resolve to v<appVersion>, the tag the release job publishes"
grace="$(awk '/terminationGracePeriodSeconds:/ {print $2; exit}' <<<"$api_deployment")"
# SHUTDOWN_DRAIN_DELAY 5s + HTTP 10s + 3 consumers x 10s + pool close 10s = 55s.
(( grace > 55 )) || fail "terminationGracePeriodSeconds is $grace; it must exceed the binary's shutdown bounds (55s)"

# No *_MODE or in-memory/permissive wording anywhere in the render.
render_all="$(helm template "$release" "$chart_dir" "${base[@]}" "${everything[@]}")"
if grep -qE '(^|[^A-Z_])[A-Z]+_MODE\b' <<<"$render_all"; then fail "the render carries a *_MODE variable, which this service does not have"; fi
if grep -qiE 'in-memory|silently runs|permissive' <<<"$render_all"$'\n'"$(cat "$chart_dir/templates/NOTES.txt")"; then
  fail "the render or NOTES.txt mentions an in-memory / permissive mode"
fi

# Only the api component is always on: one Deployment, one Service, no frontend
# (the a2a and mcp components render only when enabled, asserted below); the
# rebuild Job renders only when rebuild.enabled.
for stray in frontend projector reports analytics; do
  if grep -qE "app.kubernetes.io/component: .*$stray" <<<"$render_all"; then fail "the chart must not render a $stray component"; fi
done
[[ "$(grep -c '^kind: Deployment' <<<"$render_all")" == 1 ]] || fail "exactly one Deployment (the api) must render"
[[ "$(grep -c '^kind: Service$' <<<"$render_all")" == 1 ]] || fail "exactly one Service (the api) must render"
[[ "$(grep -c '^kind: Job$' <<<"$render_all")" == 1 ]] || fail "the rebuild Job must render when rebuild.enabled=true"
default_render="$(helm template "$release" "$chart_dir" "${base[@]}")"
if grep -q '^kind: Job$' <<<"$default_render"; then fail "the rebuild Job must be OFF by default (one-shot ops job, not a workload)"; fi
for off in HorizontalPodAutoscaler Ingress HTTPRoute; do
  if grep -q "^kind: $off" <<<"$default_render"; then fail "$off must be off by default"; fi
  grep -q "^kind: $off" <<<"$render_all" || fail "$off must render when enabled"
done

# --- the A2A agent (ADR 0007): read-only, same Postgres, port 8093 -----------------------
# Off by default: no a2a resource renders unless asked for.
if grep -q -- '-a2a' <<<"$default_render"; then fail "an a2a resource rendered with default values"; fi
a2a_args=("${base[@]}" --set a2a.enabled=true)
a2a_dep="$(helm template "$release" "$chart_dir" "${a2a_args[@]}" --show-only templates/a2a-deployment.yaml)"
grep -q '^kind: Deployment$' <<<"$a2a_dep" || fail "a2a.enabled=true must render the a2a Deployment"
grep -q 'command: \["/app/a2a"\]' <<<"$a2a_dep" || fail "the a2a Deployment must run /app/a2a"
grep -q 'app.kubernetes.io/component: a2a$' <<<"$a2a_dep" || fail "the a2a Deployment must pin component=a2a"
grep -A4 'name: DATABASE_URL$' <<<"$a2a_dep" | grep -q 'secretKeyRef:' || fail "the a2a DATABASE_URL must come from a Secret"
grep -A6 'name: MIGRATIONS_DATABASE_URL$' <<<"$a2a_dep" | grep -q 'optional: true' || fail "the a2a MIGRATIONS_DATABASE_URL must be optional: true"
[[ "$(env_value "$a2a_dep" A2A_ADDR || true)" == ":8093" ]] || fail "the a2a agent must listen on :8093 (8080 is the api)"
grep -q 'containerPort: 8093' <<<"$a2a_dep" || fail "the a2a container port must be 8093"
# The Agent Card must advertise a dialable absolute URL: it defaults to the
# release's in-cluster Service DNS (namespace-derived, so pattern-match) and
# stays overridable. A missing variable must reach the fail message, not abort
# the script under set -e, hence the `|| true`.
a2a_url="$(env_value "$a2a_dep" A2A_AGENT_URL || true)"
[[ "$a2a_url" =~ ^http://[a-z0-9.-]+-a2a\.[a-z0-9-]+\.svc\.cluster\.local:8093/$ ]] || fail "A2A_AGENT_URL default is not the in-cluster Service DNS: $a2a_url"
a2a_override="$(helm template "$release" "$chart_dir" "${a2a_args[@]}" --set a2a.agentUrl=http://gw.example/api/a2a/product-discovery/ --show-only templates/a2a-deployment.yaml)"
[[ "$(env_value "$a2a_override" A2A_AGENT_URL || true)" == "http://gw.example/api/a2a/product-discovery/" ]] || fail "a2a.agentUrl does not override A2A_AGENT_URL"
# The agent is READ-ONLY: it consumes and publishes nothing, so none of the
# Kafka / consumer / publisher side of the api may reach it, and it does not
# mount the api ConfigMap (it would inherit HTTP_ADDR).
for absent in KAFKA_BROKERS EVENT_PUBLISHER OFFER_AVAILABILITY_CONSUMER_GROUP PRODUCT_CONTENT_CONSUMER_GROUP PRICING_CONSUMER_GROUP HTTP_ADDR; do
  if grep -q "name: $absent\$" <<<"$a2a_dep"; then fail "the read-only a2a agent must not render $absent"; fi
done
if grep -q 'configMapRef:' <<<"$a2a_dep"; then fail "the a2a Deployment must not mount the api ConfigMap"; fi
# The price facet must use the api's edges, or the two surfaces disagree.
a2a_tuned="$(helm template "$release" "$chart_dir" "${a2a_args[@]}" --set 'config.priceBandEdges=1000\,2000' --show-only templates/a2a-deployment.yaml)"
[[ "$(env_value "$a2a_tuned" PRICE_BAND_EDGES || true)" == "1000,2000" ]] || fail "the a2a agent must read config.priceBandEdges like the api"
# Chart vs binary: every mandatory variable cmd/a2a reports as "<VAR> is
# required" is rendered (the regex allows digits: A2A_AGENT_URL would otherwise
# be read as A_AGENT_URL), and so is every variable it reads at all when every
# optional value is set. A new variable in cmd/a2a fails this until the chart
# carries it.
# shellcheck disable=SC2207
a2a_required=($(grep -hoE 'errors.New\("[A-Z][A-Z0-9_]+ is required' "$repo_dir"/cmd/a2a/*.go --exclude='*_test.go' | sed -E 's/errors.New\("//; s/ is required//' | sort -u))
(( ${#a2a_required[@]} == 2 )) || fail "found ${#a2a_required[@]} mandatory env names in cmd/a2a, want 2 (DATABASE_URL, A2A_AGENT_URL); the scan is looking in the wrong place"
for var in "${a2a_required[@]}"; do
  grep -q "name: $var\$" <<<"$a2a_dep" || fail "the a2a Deployment does not render $var, which cmd/a2a requires"
done
# shellcheck disable=SC2207
a2a_vars=($(grep -ohE '(Getenv|getenv|env)\("[A-Z][A-Z0-9_]*"' "$repo_dir"/cmd/a2a/*.go --exclude='*_test.go' | sed -E 's/.*\("//; s/"$//' | sort -u))
(( ${#a2a_vars[@]} >= 8 )) || fail "found only ${#a2a_vars[@]} env names in cmd/a2a; the scan is looking in the wrong place"
a2a_full="$(helm template "$release" "$chart_dir" "${a2a_args[@]}" "${everything[@]}" --show-only templates/a2a-deployment.yaml)"
for var in "${a2a_vars[@]}"; do
  grep -q "name: $var\$" <<<"$a2a_full" || fail "the a2a Deployment does not render $var, which cmd/a2a reads"
done
# Pod hardening, probes, image: the same posture as the api.
for want in 'runAsNonRoot: true' 'readOnlyRootFilesystem: true' 'allowPrivilegeEscalation: false' 'type: RuntimeDefault' 'path: /healthz'; do
  grep -q -- "$want" <<<"$a2a_dep" || fail "the a2a Deployment lacks '$want'"
done
grep -A2 'drop:' <<<"$a2a_dep" | grep -q 'ALL' || fail "the a2a container must drop ALL capabilities"
grep -q 'image: "warehouse/product-discovery:v0.1.0"' <<<"$a2a_dep" || fail "the a2a image must be the api image (every cmd/* binary is in it)"
# Service: component=a2a, port 8093, never the api's pods.
a2a_svc="$(helm template "$release" "$chart_dir" "${a2a_args[@]}" --show-only templates/a2a-service.yaml)"
grep -A3 'selector:' <<<"$a2a_svc" | grep -q 'app.kubernetes.io/name: product-discovery' || fail "the a2a Service selector lost the base labels"
grep -A4 'selector:' <<<"$a2a_svc" | grep -q 'app.kubernetes.io/component: a2a$' || fail "the a2a Service must select component=a2a"
grep -q 'port: 8093' <<<"$a2a_svc" || fail "the a2a Service must serve port 8093"
# Route: off unless asked, never without the agent, prefix rewritten to /.
if helm template "$release" "$chart_dir" "${a2a_args[@]}" | grep -q 'kind: HTTPRoute'; then fail "the a2a route must be OFF by default (a2a.route.enabled)"; fi
if helm template "$release" "$chart_dir" "${base[@]}" --set a2a.route.enabled=true | grep -q -- '-a2a'; then fail "a2a.route.enabled without a2a.enabled must render nothing"; fi
a2a_route="$(helm template "$release" "$chart_dir" "${a2a_args[@]}" --set a2a.route.enabled=true \
  --set a2a.route.parentRefs[0].name=warehouse-gateway --set a2a.route.parentRefs[0].namespace=kong --show-only templates/a2a-route.yaml)"
grep -q 'kind: HTTPRoute' <<<"$a2a_route" || fail "a2a.route.enabled=true must render the a2a HTTPRoute"
grep -q 'value: /api/a2a/product-discovery$' <<<"$a2a_route" || fail "the a2a route must match /api/a2a/product-discovery"
grep -q 'replacePrefixMatch: /$' <<<"$a2a_route" || fail "the a2a route must rewrite its prefix to / (the JSON-RPC root and the well-known card)"
grep -q 'name: warehouse-gateway' <<<"$a2a_route" || fail "the a2a route lost its parentRefs"
grep -A1 'backendRefs:' <<<"$a2a_route" | grep -q -- '-a2a$' || fail "the a2a route must route to the a2a Service only"
grep -q 'port: 8093' <<<"$a2a_route" || fail "the a2a route must target port 8093"

# --- the MCP server (ADR 0009): read-only, same Postgres, port 8090 ----------------------
# Off by default: no mcp resource renders unless asked for.
if grep -q -- '-mcp' <<<"$default_render"; then fail "an mcp resource rendered with default values"; fi
if grep -q -- '-mcp' <<<"$render_all"; then fail "an mcp resource rendered without mcp.enabled (the everything set leaves it off)"; fi
mcp_args=("${base[@]}" --set mcp.enabled=true)
mcp_dep="$(helm template "$release" "$chart_dir" "${mcp_args[@]}" --show-only templates/mcp-deployment.yaml)"
grep -q '^kind: Deployment$' <<<"$mcp_dep" || fail "mcp.enabled=true must render the mcp Deployment"
grep -q 'command: \["/app/mcp"\]' <<<"$mcp_dep" || fail "the mcp Deployment must run /app/mcp"
grep -q 'app.kubernetes.io/component: mcp$' <<<"$mcp_dep" || fail "the mcp Deployment must pin component=mcp"
grep -A4 'name: DATABASE_URL$' <<<"$mcp_dep" | grep -q 'secretKeyRef:' || fail "the mcp DATABASE_URL must come from a Secret"
grep -A6 'name: MIGRATIONS_DATABASE_URL$' <<<"$mcp_dep" | grep -q 'optional: true' || fail "the mcp MIGRATIONS_DATABASE_URL must be optional: true"
[[ "$(env_value "$mcp_dep" MCP_ADDR || true)" == ":8090" ]] || fail "the mcp server must listen on :8090 (8080 is the api, 8093 the a2a agent)"
grep -q 'containerPort: 8090' <<<"$mcp_dep" || fail "the mcp container port must be 8090"
# The server is READ-ONLY: it consumes and publishes nothing, so none of the
# Kafka / consumer / publisher side of the api may reach it, no auth variable
# exists, and it does not mount the api ConfigMap (it would inherit HTTP_ADDR).
for absent in KAFKA_BROKERS EVENT_PUBLISHER OFFER_AVAILABILITY_CONSUMER_GROUP PRODUCT_CONTENT_CONSUMER_GROUP PRICING_CONSUMER_GROUP HTTP_ADDR A2A_ADDR A2A_AGENT_URL; do
  if grep -q "name: $absent\$" <<<"$mcp_dep"; then fail "the read-only mcp server must not render $absent"; fi
done
if grep -qiE 'name: [A-Z_]*(API_KEY|TOKEN|BEARER|AUTH)' <<<"$mcp_dep"; then fail "the mcp server has no auth variable (auth is reverted fleet-wide)"; fi
if grep -q 'configMapRef:' <<<"$mcp_dep"; then fail "the mcp Deployment must not mount the api ConfigMap"; fi
# The price facet must use the api's edges, or the two surfaces disagree.
mcp_tuned="$(helm template "$release" "$chart_dir" "${mcp_args[@]}" --set 'config.priceBandEdges=1000\,2000' --show-only templates/mcp-deployment.yaml)"
[[ "$(env_value "$mcp_tuned" PRICE_BAND_EDGES || true)" == "1000,2000" ]] || fail "the mcp server must read config.priceBandEdges like the api"
# Chart vs binary: every mandatory variable cmd/mcp reports as "<VAR> is
# required" is rendered, and so is every variable it reads at all when every
# optional value is set. A new variable in cmd/mcp fails this until the chart
# carries it.
# shellcheck disable=SC2207
mcp_required=($(grep -hoE 'errors.New\("[A-Z][A-Z0-9_]+ is required' "$repo_dir"/cmd/mcp/*.go --exclude='*_test.go' | sed -E 's/errors.New\("//; s/ is required//' | sort -u))
(( ${#mcp_required[@]} == 1 )) || fail "found ${#mcp_required[@]} mandatory env names in cmd/mcp, want 1 (DATABASE_URL); the scan is looking in the wrong place"
for var in "${mcp_required[@]}"; do
  grep -q "name: $var\$" <<<"$mcp_dep" || fail "the mcp Deployment does not render $var, which cmd/mcp requires"
done
# shellcheck disable=SC2207
mcp_vars=($(grep -ohE '(Getenv|getenv|env)\("[A-Z][A-Z0-9_]*"' "$repo_dir"/cmd/mcp/*.go --exclude='*_test.go' | sed -E 's/.*\("//; s/"$//' | sort -u))
(( ${#mcp_vars[@]} >= 8 )) || fail "found only ${#mcp_vars[@]} env names in cmd/mcp; the scan is looking in the wrong place"
mcp_full="$(helm template "$release" "$chart_dir" "${mcp_args[@]}" "${everything[@]}" --show-only templates/mcp-deployment.yaml)"
for var in "${mcp_vars[@]}"; do
  grep -q "name: $var\$" <<<"$mcp_full" || fail "the mcp Deployment does not render $var, which cmd/mcp reads"
done
# Pod hardening, probes, image: the same posture as the api.
for want in 'runAsNonRoot: true' 'readOnlyRootFilesystem: true' 'allowPrivilegeEscalation: false' 'type: RuntimeDefault' 'path: /healthz'; do
  grep -q -- "$want" <<<"$mcp_dep" || fail "the mcp Deployment lacks '$want'"
done
grep -A2 'drop:' <<<"$mcp_dep" | grep -q 'ALL' || fail "the mcp container must drop ALL capabilities"
grep -q 'image: "warehouse/product-discovery:v0.1.0"' <<<"$mcp_dep" || fail "the mcp image must be the api image (every cmd/* binary is in it)"
# Service: component=mcp, port 8090, never the api's or the a2a agent's pods.
mcp_svc="$(helm template "$release" "$chart_dir" "${mcp_args[@]}" --show-only templates/mcp-service.yaml)"
grep -A3 'selector:' <<<"$mcp_svc" | grep -q 'app.kubernetes.io/name: product-discovery' || fail "the mcp Service selector lost the base labels"
grep -A4 'selector:' <<<"$mcp_svc" | grep -q 'app.kubernetes.io/component: mcp$' || fail "the mcp Service must select component=mcp"
grep -q 'port: 8090' <<<"$mcp_svc" || fail "the mcp Service must serve port 8090"
# Route: off unless asked, never without the server, prefix rewritten to /mcp.
if helm template "$release" "$chart_dir" "${mcp_args[@]}" | grep -q 'kind: HTTPRoute'; then fail "the mcp route must be OFF by default (mcp.route.enabled)"; fi
if helm template "$release" "$chart_dir" "${base[@]}" --set mcp.route.enabled=true | grep -q -- '-mcp'; then fail "mcp.route.enabled without mcp.enabled must render nothing"; fi
mcp_route="$(helm template "$release" "$chart_dir" "${mcp_args[@]}" --set mcp.route.enabled=true \
  --set mcp.route.parentRefs[0].name=warehouse-gateway --set mcp.route.parentRefs[0].namespace=kong --show-only templates/mcp-route.yaml)"
grep -q 'kind: HTTPRoute' <<<"$mcp_route" || fail "mcp.route.enabled=true must render the mcp HTTPRoute"
grep -q 'value: /api/mcp/product-discovery$' <<<"$mcp_route" || fail "the mcp route must match /api/mcp/product-discovery"
grep -q 'replacePrefixMatch: /mcp$' <<<"$mcp_route" || fail "the mcp route must rewrite its prefix to /mcp (the SDK's canonical endpoint)"
grep -q 'name: warehouse-gateway' <<<"$mcp_route" || fail "the mcp route lost its parentRefs"
grep -A1 'backendRefs:' <<<"$mcp_route" | grep -q -- '-mcp$' || fail "the mcp route must route to the mcp Service only"
grep -q 'port: 8090' <<<"$mcp_route" || fail "the mcp route must target port 8090"
# The a2a agent and the mcp server are independent components: either alone
# renders only its own pods, and both together render both.
only_a2a="$(helm template "$release" "$chart_dir" "${a2a_args[@]}")"
if grep -q -- '-mcp' <<<"$only_a2a"; then fail "a2a.enabled alone must not render the mcp server"; fi
only_mcp="$(helm template "$release" "$chart_dir" "${mcp_args[@]}")"
if grep -q -- '-a2a' <<<"$only_mcp"; then fail "mcp.enabled alone must not render the a2a agent"; fi

# --- refusals: the mandatory values name themselves ---------------------------------
expect_refusal() { # expect_refusal <why> <needle> <helm args...>
  local why="$1" needle="$2" err; shift 2
  if err="$(helm template "$release" "$chart_dir" "$@" 2>&1)"; then
    fail "the chart must refuse to render: $why"
  fi
  grep -qF -- "$needle" <<<"$err" || fail "the refusal for '$why' does not name '$needle':
$err"
}
# args that satisfy everything except the one value a case removes.
mandatory_except() { # mandatory_except <database|kafka|<group key>>
  local skip="$1" out=()
  [[ "$skip" == database ]] || out+=(--set database.url=postgres://u@h/db)
  [[ "$skip" == kafka ]] || out+=(--set kafka.brokers=k:9092)
  for g in "${groups[@]}"; do
    [[ "${g%%:*}" == "$skip" ]] || out+=(--set "config.${g%%:*}=${g#*:}")
  done
  printf '%s\n' "${out[@]}"
}
refusal_without() { # refusal_without <value to leave out> <needle>
  local args=()
  while IFS= read -r line; do args+=("$line"); done < <(mandatory_except "$1")
  expect_refusal "no $1" "$2" "${args[@]}"
}
refusal_without database "database.url or database.existingSecret"
refusal_without kafka "kafka.brokers"
for g in "${groups[@]}"; do refusal_without "${g%%:*}" "config.${g%%:*}"; done
expect_refusal "a *_MODE through extraEnv" "_MODE" "${base[@]}" --set 'extraEnv[0].name=CACHE_MODE' --set 'extraEnv[0].value=permissive'
expect_refusal "a *_MODE through extraEnv (off)" "_MODE" "${base[@]}" --set 'extraEnv[0].name=DEMAND_MODE' --set 'extraEnv[0].value=off'
expect_refusal "a consumer group through extraEnv" "PRODUCT_CONTENT_CONSUMER_GROUP" "${base[@]}" --set 'extraEnv[0].name=PRODUCT_CONTENT_CONSUMER_GROUP' --set 'extraEnv[0].value=x'
expect_refusal "a chart-owned variable through extraEnv" "DATABASE_URL" "${base[@]}" --set 'extraEnv[0].name=DATABASE_URL' --set 'extraEnv[0].value=x'
expect_refusal "a rebuild source URL through extraEnv" "OFFER_AVAILABILITY_URL" "${base[@]}" --set 'extraEnv[0].name=OFFER_AVAILABILITY_URL' --set 'extraEnv[0].value=x'
expect_refusal "a grace period under the shutdown bounds" "terminationGracePeriodSeconds" "${base[@]}" --set terminationGracePeriodSeconds=50
expect_refusal "a grace period equal to the shutdown bounds" "must exceed 55" "${base[@]}" --set terminationGracePeriodSeconds=55
expect_refusal "no grace period" "terminationGracePeriodSeconds" "${base[@]}" --set terminationGracePeriodSeconds=0
helm template "$release" "$chart_dir" "${base[@]}" --set terminationGracePeriodSeconds=56 >/dev/null \
  || fail "a 56s grace period (just above the 55s bounds) must still render"
# A longer drain delay raises the bar by the same amount.
expect_refusal "a 30s drain delay with the default grace period" "must exceed 80" "${base[@]}" --set config.shutdownDrainDelay=30s
helm template "$release" "$chart_dir" "${base[@]}" --set config.shutdownDrainDelay=30s --set terminationGracePeriodSeconds=81 >/dev/null \
  || fail "a 30s drain delay with an 81s grace period must render"
expect_refusal "a drain delay the chart cannot size" "config.shutdownDrainDelay" "${base[@]}" --set config.shutdownDrainDelay=soon
expect_refusal "an http address off the container port" "config.httpAddr" "${base[@]}" --set config.httpAddr=:9090
# The a2a agent refuses a listen address off its container port, a route with
# no path and a non-absolute agent URL, naming the value.
expect_refusal "an a2a address off the container port" "a2a.httpAddr" "${base[@]}" --set a2a.enabled=true --set a2a.httpAddr=:9090
expect_refusal "an a2a route without a path" "a2a.route.path" "${base[@]}" --set a2a.enabled=true --set a2a.route.enabled=true --set a2a.route.path=
expect_refusal "a relative a2a agent URL" "a2a.agentUrl" "${base[@]}" --set a2a.enabled=true --set a2a.agentUrl=/api/a2a
helm template "$release" "$chart_dir" "${base[@]}" --set a2a.httpAddr=:9090 >/dev/null \
  || fail "a2a.httpAddr is only checked while a2a.enabled (the agent is off by default)"
# The mcp server refuses a listen address off its container port and a route
# with no path, naming the value.
expect_refusal "an mcp address off the container port" "mcp.httpAddr" "${base[@]}" --set mcp.enabled=true --set mcp.httpAddr=:9090
expect_refusal "an mcp route without a path" "mcp.route.path" "${base[@]}" --set mcp.enabled=true --set mcp.route.enabled=true --set mcp.route.path=
helm template "$release" "$chart_dir" "${base[@]}" --set mcp.httpAddr=:9090 >/dev/null \
  || fail "mcp.httpAddr is only checked while mcp.enabled (the server is off by default)"
# The rebuild Job refuses a missing source URL, naming the value.
for src in offerAvailabilityUrl:OFFER_AVAILABILITY_URL pricingUrl:PRICING_URL productContentUrl:PRODUCT_CONTENT_URL; do
  args=("${base[@]}" --set rebuild.enabled=true
    --set rebuild.sources.offerAvailabilityUrl=http://oa.invalid
    --set rebuild.sources.pricingUrl=http://p.invalid
    --set rebuild.sources.productContentUrl=http://pc.invalid
    --set "rebuild.sources.${src%%:*}=")
  expect_refusal "rebuild without ${src%%:*}" "rebuild.sources.${src%%:*}" "${args[@]}"
done

# The full render (ct lint's all-components values file) carries every optional
# template together: one Deployment and one Service per component (api, a2a, mcp).
together="$(helm template "$release" "$chart_dir" -f "$chart_dir/ci/all-components-values.yaml")"
grep -q 'app.kubernetes.io/component: api$' <<<"$together" || fail "the full render lacks the api component"
grep -q 'app.kubernetes.io/component: a2a$' <<<"$together" || fail "the full render lacks the a2a component"
grep -q 'app.kubernetes.io/component: mcp$' <<<"$together" || fail "the full render lacks the mcp component"
[[ "$(grep -c '^kind: Deployment' <<<"$together")" == 3 ]] || fail "the full render must carry exactly the api, a2a and mcp Deployments"
[[ "$(grep -c '^kind: Service$' <<<"$together")" == 3 ]] || fail "the full render must carry exactly the api, a2a and mcp Services"
[[ "$(grep -c '^kind: HTTPRoute' <<<"$together")" == 3 ]] || fail "the full render must carry the api HTTPRoute, the a2a one and the mcp one"
[[ "$(grep -c '^kind: Job$' <<<"$together")" == 1 ]] || fail "the full render must carry the rebuild Job (ci enables it)"

# Observability standard v2 (ADR 0012): every component gets the OTLP endpoint,
# its own service name, the version and the environment.
obs=("${base[@]}" "${everything[@]}" --set mcp.enabled=true --set a2a.enabled=true --set environment=obs-test --set image.tag=9.9.9)
for component in deployment:product-discovery mcp-deployment:product-discovery-mcp \
  a2a-deployment:product-discovery-a2a rebuild-job:product-discovery-rebuild; do
  rendered="$(helm template "$release" "$chart_dir" "${obs[@]}" --show-only "templates/${component%%:*}.yaml")"
  for kv in "OTEL_EXPORTER_OTLP_ENDPOINT=otel-collector.observability.svc.cluster.local:4317" \
    "OTEL_SERVICE_NAME=${component#*:}" SERVICE_VERSION=9.9.9 ENVIRONMENT=obs-test; do
    [[ "$(env_value "$rendered" "${kv%%=*}")" == "${kv#*=}" ]] || fail "${component%%:*}: want $kv"
  done
done
agents="$(helm template "$release" "$chart_dir" "${obs[@]}" --set agents.colocate=true --show-only templates/agents-deployment.yaml)"
for var in OTEL_EXPORTER_OTLP_ENDPOINT OTEL_SERVICE_NAME SERVICE_VERSION ENVIRONMENT; do
  [[ "$(grep -c "name: $var\$" <<<"$agents")" == 2 ]] || fail "agents-deployment: $var must be set on both containers"
done

echo "PASS: product-discovery chart render assertions"
