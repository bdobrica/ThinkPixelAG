# Configuration Reference

ThinkPixelAG configuration is typed, validated before startup, and loaded with
this precedence:

1. safe built-in defaults
2. optional JSON file selected by `THINKPIXELAG_CONFIG_FILE` or `--config-file`
3. `THINKPIXELAG_*` environment variables
4. non-secret command-line flags

The deployment file accepts one JSON object, up to 1 MiB. For each non-secret
setting in the table, remove `THINKPIXELAG_` and lowercase the remaining name
to get its file key. Use strings for durations and endpoints, JSON scalars or
their environment string equivalents for numbers and booleans, and JSON objects
or arrays (or their string equivalents) for structured `runtime_*` settings.
Restart the service to apply changes.

```json
{
  "runtime_file": "/etc/thinkpixelag/runtime.json",
  "http_handler_timeout": "22s",
  "http_write_timeout": "30s",
  "database_statement_timeout": "18s",
  "database_lock_timeout": "8s",
  "tool_authorization_read_ttl": "25s"
}
```

The governed runtime can be configured either through a separate runtime JSON
selected by `runtime_file` / `THINKPIXELAG_RUNTIME_FILE` / `--runtime-file`, or
directly through the `runtime_*` keys in `THINKPIXELAG_CONFIG_FILE` or the
corresponding `THINKPIXELAG_RUNTIME_*` environment variables and flags. When
both `runtime_file` and inline `runtime_*` settings are supplied, inline
deployment-file, environment, and flag values override the corresponding fields
from the runtime file. Use a separate Secret for the cursor HMAC key and other
credentials. Unknown or repeated file keys, environment-only settings in the
file, unknown prefixed environment variables, unknown flags, and positional
arguments are startup errors. Startup validates the effective setting bounds
and required values without contacting dependencies. Readiness checks live
dependencies after startup.

Size the caller's timeout above the AG handler deadline and leave time for
response delivery under the server write timeout. Within the handler budget,
allow for policy evaluation, database lock waits and durable commits. An AG
read decision still expires at the earliest applicable read TTL, caller
deadline, worker lease expiry or Run deadline.

## Settings

| Environment variable | Flag | Default | Required / validation |
|---|---|---|---|
| `THINKPIXELAG_ENVIRONMENT` | `--environment` | `local` | `local`, `test`, or `production` |
| `THINKPIXELAG_HTTP_ADDRESS` | `--http-address` | `:8080` | valid `host:port` |
| `THINKPIXELAG_HTTP_MAX_HEADER_BYTES` | `--http-max-header-bytes` | `1048576` | 1 KiB through 16 MiB |
| `THINKPIXELAG_HTTP_MAX_BODY_BYTES` | `--http-max-body-bytes` | `1048576` | 1 byte through 64 MiB; handlers may impose smaller endpoint limits |
| `THINKPIXELAG_HTTP_READ_HEADER_TIMEOUT` | `--http-read-header-timeout` | `5s` | greater than zero, at most `5m` |
| `THINKPIXELAG_HTTP_READ_TIMEOUT` | `--http-read-timeout` | `15s` | greater than zero, at most `5m` |
| `THINKPIXELAG_HTTP_HANDLER_TIMEOUT` | `--http-handler-timeout` | `15s` | context deadline; greater than zero, at most `5m` |
| `THINKPIXELAG_HTTP_WRITE_TIMEOUT` | `--http-write-timeout` | `30s` | greater than zero, at most `5m` |
| `THINKPIXELAG_HTTP_IDLE_TIMEOUT` | `--http-idle-timeout` | `1m` | greater than zero, at most `5m` |
| `THINKPIXELAG_HTTP_SHUTDOWN_TIMEOUT` | `--http-shutdown-timeout` | `20s` | greater than zero, at most `5m` |
| `THINKPIXELAG_TOOL_AUTHORIZATION_READ_TTL` | `--tool-authorization-read-ttl` | `5s` | from `1ms` through `30s` for a trusted TG request with `risk=read` and `side_effect=false` |
| `THINKPIXELAG_DATABASE_URL` | none | none | required; `postgres://` or `postgresql://` |
| `THINKPIXELAG_DATABASE_CONNECT_TIMEOUT` | `--database-connect-timeout` | `5s` | greater than zero, at most `5m` |
| `THINKPIXELAG_DATABASE_HEALTH_TIMEOUT` | `--database-health-timeout` | `2s` | dependency probe deadline |
| `THINKPIXELAG_DATABASE_STATEMENT_TIMEOUT` | `--database-statement-timeout` | `10s` | server-enforced statement deadline |
| `THINKPIXELAG_DATABASE_LOCK_TIMEOUT` | `--database-lock-timeout` | `2s` | server-enforced lock wait deadline |
| `THINKPIXELAG_DATABASE_MAX_CONNECTION_LIFETIME` | `--database-max-connection-lifetime` | `30m` | greater than zero, at most `24h` |
| `THINKPIXELAG_DATABASE_MAX_CONNECTION_IDLE_TIME` | `--database-max-connection-idle-time` | `5m` | greater than zero, at most `24h` |
| `THINKPIXELAG_DATABASE_MIN_CONNECTIONS` | `--database-min-connections` | `1` | from zero through max connections |
| `THINKPIXELAG_DATABASE_MAX_CONNECTIONS` | `--database-max-connections` | `20` | from one through 1000 |
| `THINKPIXELAG_LOG_LEVEL` | `--log-level` | `info` | `debug`, `info`, `warn`, or `error` |
| `THINKPIXELAG_OPA_URL` | `--opa-url` | `http://127.0.0.1:8181` | absolute HTTP(S), no credentials/query/fragment; production requires HTTPS except loopback |
| `THINKPIXELAG_OPA_DECISION_PATH` | `--opa-decision-path` | `/v1/data/thinkpixelag/authorization/decision` | absolute path without query/fragment |
| `THINKPIXELAG_OPA_TIMEOUT` | `--opa-timeout` | `2s` | greater than zero, at most `5m` |
| `THINKPIXELAG_OPA_DECISION_MAX_TTL` | `--opa-decision-max-ttl` | `30s` | maximum policy-returned TTL; greater than zero, at most `5m` |
| `THINKPIXELAG_OPA_BUNDLE_MAX_AGE` | `--opa-bundle-max-age` | `5m` | local activation freshness bound; greater than zero, at most `5m` |
| `THINKPIXELAG_OPA_MAX_CONNECTIONS` | `--opa-max-connections` | `32` | maximum OPA HTTP connections per host; from `1` through `1000` |
| `THINKPIXELAG_OPA_BEARER_TOKEN` | none | unset | optional secret |
| `THINKPIXELAG_METRICS_ENABLED` | `--metrics-enabled` | `true` | boolean; disabled mode exposes an empty private registry |
| `THINKPIXELAG_OPERATIONAL_METRICS_INTERVAL` | `--operational-metrics-interval` | `15s` | operational metrics refresh interval; from `1s` through `5m` |
| `THINKPIXELAG_TRACING_MODE` | `--tracing-mode` | `noop` | `noop` or `otlp` |
| `THINKPIXELAG_SERVICE_NAME` | `--service-name` | `thinkpixelag` | 1–64 bytes, no surrounding whitespace/control characters |
| `THINKPIXELAG_OTLP_ENDPOINT` | `--otlp-endpoint` | `http://127.0.0.1:4318` | collector base HTTP(S) URL; production requires HTTPS except loopback |
| `THINKPIXELAG_TRACE_SAMPLE_RATIO` | `--trace-sample-ratio` | `1` | finite number from `0` through `1` |
| `THINKPIXELAG_TRACE_EXPORT_TIMEOUT` | `--trace-export-timeout` | `5s` | greater than zero, at most `5m` |
| `THINKPIXELAG_TRACE_BATCH_TIMEOUT` | `--trace-batch-timeout` | `5s` | greater than zero, at most `5m` |
| `THINKPIXELAG_VALKEY_URL` | none | unset | optional `redis://` or `rediss://`; production requires TLS except loopback |
| `THINKPIXELAG_VALKEY_CACHE_HMAC_KEY` | none | unset | required when Valkey is enabled; secret of at least 32 bytes used to authenticate cache entries, including runtime throughput hints |
| `THINKPIXELAG_VALKEY_TIMEOUT` | `--valkey-timeout` | `500ms` | greater than zero, at most `5m` |
| `THINKPIXELAG_OIDC_ISSUER_URL` | `--oidc-issuer-url` | none | required absolute HTTP(S), no credentials/query/fragment; HTTPS except loopback |
| `THINKPIXELAG_OIDC_AUDIENCE` | `--oidc-audience` | none | required, no surrounding whitespace or control characters |
| `THINKPIXELAG_OIDC_ALGORITHMS` | `--oidc-algorithms` | `RS256` | unique subset of `RS256,ES256`; never inferred from a token |
| `THINKPIXELAG_OIDC_TENANT_CLAIM` | `--oidc-tenant-claim` | `tenant_id` | safe authoritative tenant claim name |
| `THINKPIXELAG_OIDC_ROLES_CLAIM` | `--oidc-roles-claim` | `roles` | safe claim name distinct from tenant claim |
| `THINKPIXELAG_OIDC_ROLE_MAPPINGS` | `--oidc-role-mappings` | empty | comma-separated `external=internal`; unmapped roles are discarded |
| `THINKPIXELAG_OIDC_DISCOVERY_TIMEOUT` | `--oidc-discovery-timeout` | `5s` | discovery/JWKS deadline; greater than zero, at most `5m` |
| `THINKPIXELAG_OIDC_JWKS_MIN_TTL` | `--oidc-jwks-min-ttl` | `1m` | lower bound for provider cache advice |
| `THINKPIXELAG_OIDC_JWKS_MAX_TTL` | `--oidc-jwks-max-ttl` | `1h` | upper bound for provider cache advice |
| `THINKPIXELAG_OIDC_JWKS_STALE_TTL` | `--oidc-jwks-stale-ttl` | `6h` | final known-key outage bound |
| `THINKPIXELAG_OIDC_CLOCK_SKEW` | `--oidc-clock-skew` | `30s` | zero through `5m` |
| `THINKPIXELAG_OIDC_MAX_TOKEN_AGE` | `--oidc-max-token-age` | `24h` | maximum `exp-iat`, at most seven days |
| `THINKPIXELAG_RUNTIME_FILE` | `--runtime-file` | unset | mounted runtime JSON; enables governed routes |
| `THINKPIXELAG_RUNTIME_POLICY_CHANNEL` | `--runtime-policy-channel` | unset | governed runtime policy channel (e.g. `stable`); enables governed routes inline |
| `THINKPIXELAG_RUNTIME_AUTHORITY_CONSTRAINTS` | `--runtime-authority-constraints` | unset | JSON object of integer admission ceilings; required when governed routes are enabled |
| `THINKPIXELAG_RUNTIME_TRUSTED_ADDRESS` | `--runtime-trusted-address` | unset | trusted mTLS listen address (`host:port`); requires TLS/CA/bindings paths |
| `THINKPIXELAG_RUNTIME_TLS_CERTIFICATE` | `--runtime-tls-certificate` | unset | mounted server TLS certificate path for trusted listener |
| `THINKPIXELAG_RUNTIME_TLS_KEY` | `--runtime-tls-key` | unset | mounted server TLS private key path for trusted listener |
| `THINKPIXELAG_RUNTIME_CLIENT_CA` | `--runtime-client-ca` | unset | mounted client CA bundle path for trusted listener |
| `THINKPIXELAG_RUNTIME_WORKLOAD_BINDINGS` | `--runtime-workload-bindings` | unset | mounted `thinkpixelag.workload-identity/v1` bindings JSON path |
| `THINKPIXELAG_RUNTIME_LOCAL_POLICY_KEY` | `--runtime-local-policy-key` | unset | local/test-only ADR-0016 Ed25519 seed file path (`0600`) |
| `THINKPIXELAG_RUNTIME_ROLE_MAPPINGS_MODE` | `--runtime-role-mappings-mode` | `file` | `file` or `api` (`api` requires local policy key) |
| `THINKPIXELAG_RUNTIME_INTEGRATIONS_MODE` | `--runtime-integrations-mode` | `file` | `file` or `api` (`api` requires local policy key and allowed origins) |
| `THINKPIXELAG_RUNTIME_OPA_ALLOWED_ORIGINS` | `--runtime-opa-allowed-origins` | unset | allowed OPA origins (comma-separated or JSON array) |
| `THINKPIXELAG_RUNTIME_OPA_SECRET_FILES` | `--runtime-opa-secret-files` | unset | protected OPA token alias-to-file mappings (JSON object or `alias=path,...`) |
| `THINKPIXELAG_CURSOR_HMAC_KEY` | none | unset | at least 32 bytes when governed runtime is enabled; invalid when disabled |
| `THINKPIXELAG_SIGNING_PROVIDER` | `--signing-provider` | `disabled` | `disabled`, `kms`, `hsm`; production requires `kms` or `hsm` |
| `THINKPIXELAG_SIGNING_KEY_ID` | `--signing-key-id` | unset | managed provider requires an opaque key reference, never a private key/file path |
| `THINKPIXELAG_SIGNING_ALGORITHM` | `--signing-algorithm` | `ED25519` | `ED25519`, `ECDSA_SHA256`, `RSA_PSS_SHA256` |
| `THINKPIXELAG_EVIDENCE_SINK_ID` | `--evidence-sink-id` | unset | stable sink ID, 1–256 canonical bytes; required with export |
| `THINKPIXELAG_EVIDENCE_ENDPOINT` | `--evidence-endpoint` | unset | HTTPS, even locally; required with export |
| `THINKPIXELAG_EVIDENCE_BEARER_TOKEN` | none | unset | required with export; secret with no line breaks |
| `THINKPIXELAG_EVIDENCE_TIMEOUT` | `--evidence-timeout` | `5s` | greater than zero, at most `5m` |
| `THINKPIXELAG_EVIDENCE_RETRY_INTERVAL` | `--evidence-retry-interval` | `1s` | exporter idle/error retry wait; from `100ms` through `5m` |
| `THINKPIXELAG_EVIDENCE_MAX_RESPONSE_BYTES` | `--evidence-max-response-bytes` | `65536` | receipt bound from 1 through 1048576 when export is enabled |
| `THINKPIXELAG_IDEMPOTENCY_LEASE` | `--idempotency-lease` | `1m` | idempotency acquisition lease; from `1s` through `5m` |
| `THINKPIXELAG_IDEMPOTENCY_TTL` | `--idempotency-ttl` | `24h` | idempotency response retention; from `1m` through `168h` |
| `THINKPIXELAG_STREAM_HEARTBEAT_INTERVAL` | `--stream-heartbeat-interval` | `15s` | SSE heartbeat interval; from `1s` through `5m` |
| `THINKPIXELAG_STREAM_POLL_INTERVAL` | `--stream-poll-interval` | `1s` | SSE database poll interval; from `100ms` through `1m` |
| `THINKPIXELAG_STREAM_WRITE_TIMEOUT` | `--stream-write-timeout` | `5s` | SSE write deadline; from `100ms` through `5m` |
| `THINKPIXELAG_STREAM_MAX_EVENTS` | `--stream-max-events` | `100000` | maximum Run events retained per stream replay; `1` through `1000000` |
| `THINKPIXELAG_REVOCATION_CURSOR_RETENTION` | `--revocation-cursor-retention` | `24h` | revocation distribution cursor retention; from `1m` through `168h` |
| `THINKPIXELAG_MIGRATIONS_DIRECTORY` | `--directory` (`thinkpixelag-migrate`) | `/migrations` | immutable SQL migrations directory used by `thinkpixelag-migrate` |

Durations use Go syntax such as `500ms`, `5s`, or `2m`.

## Secret handling

Supply database and Valkey URLs, cache/cursor HMAC keys, and OPA/evidence bearer
tokens through the environment.
In Kubernetes, populate these variables through `Secret` references or workload
identity integrations; never place values in a committed ConfigMap or manifest.

The typed `Secret` wrapper and top-level configuration implement redacted
ordinary, Go-syntax, and JSON rendering. Safe startup rendering reports only
whether a secret is configured. Code must not log the result of `Secret.Value()`
or copy secret values into errors, metrics, traces, or policy input.

Issuer and OPA endpoint URLs are operational metadata rather than credentials,
but URL user information, queries, and fragments are rejected so tokens cannot
be smuggled into values that are safe to render. Database and Valkey URLs are
treated as entirely secret even when they contain no inline password.

## Minimal local example

```sh
export THINKPIXELAG_DATABASE_URL='postgresql://thinkpixelag_local:thinkpixelag_local_only_change_me@127.0.0.1:5432/thinkpixelag_local?sslmode=disable'
export THINKPIXELAG_OPA_URL='http://127.0.0.1:8181'
# Only after `make dev-up-valkey`:
# export THINKPIXELAG_VALKEY_URL='redis://:thinkpixelag_valkey_local_only_change_me@127.0.0.1:6379/0'
# Also deliver THINKPIXELAG_VALKEY_CACHE_HMAC_KEY (at least 32 bytes) if enabling it.
export THINKPIXELAG_OIDC_ISSUER_URL='http://127.0.0.1:5556/dex'
export THINKPIXELAG_OIDC_AUDIENCE='thinkpixelag-local'
```

These credentials match `compose.yaml` and are for isolated local development
only. Start them with `make dev-up` or `make dev-up-valkey`. If `.env` overrides
a published port, update the corresponding URL. Production identity, database,
OPA, and optional Valkey configuration must use managed secret delivery and
encrypted transport as described above.

OIDC discovery is limited to the configured issuer and its `jwks_uri` must use
the same scheme and authority. HTTPS is mandatory except for numeric loopback
development endpoints. Protected handlers accept only an Authorization bearer
token; tenant/principal/role forwarding headers and request tenant fields are
rejected. See [authentication and tenant mapping](security/authentication.md).

## Governed runtime composition

Set `THINKPIXELAG_RUNTIME_FILE` to a mounted JSON file to opt into the governed
API handlers. Without it, the existing operational-endpoint startup is retained.
Set `THINKPIXELAG_CURSOR_HMAC_KEY` separately through secret delivery (at least
32 bytes, shared across replicas); the runtime derives separate Run and
revocation cursor keys. Rotating this key invalidates existing cursors.

Minimal runtime file:

```json
{
  "policy_channel": "stable",
  "authority_constraints": {
    "max_execution_time_seconds": 3600,
    "max_llm_tokens": 10000,
    "max_tool_calls": 1000,
    "max_active_children": 10,
    "max_total_children": 100,
    "max_delegation_depth": 3
  }
}
```

Ceilings are deployment inputs, not caller grants. Unknown keys, negative or
noninteger values, numbers above 2^53, and execution times outside 1–604800
seconds are rejected. The existing OIDC issuer/audience/role mappings and OPA
settings apply. Authenticated identity selects the tenant repository; every
policy decision checks live authoritative revocation state. This initial
composition does not enable the optional decision cache or a Run worker.
The local signing profile below adds registration and policy administration.

When `THINKPIXELAG_VALKEY_URL` and `THINKPIXELAG_VALKEY_CACHE_HMAC_KEY`
are configured, trusted usage handling uses the existing optional throughput
accelerator. It stores integrity-protected exhausted-window hints; PostgreSQL
still validates usage, exact replay, balances and rate limits. Cache connection,
authentication, integrity and write failures fall back to PostgreSQL without
changing grants. Valkey is not a readiness dependency. This wiring does not
enable cached policy decisions: protected requests retain live OPA and
authoritative revocation checks. Leaving Valkey unset preserves the uncached
path.

To enable trusted usage, settlement, and revocation distribution, supply all of
`trusted_address`, `tls_certificate`, `tls_key`, `client_ca`, and
`workload_bindings`. The first is a separate listen address; the remaining four
are mounted file paths. The listener requires verified client certificates and
the existing `thinkpixelag.workload-identity/v1` URI-SAN binding contract. Public
routes never accept workload identity through caller-controlled headers.
Bindings are loaded at startup; restart replicas to update them. Use the
managed identity/trust distribution described in the security documentation
for production; the load fixture is test-only.

When sink ID, HTTPS endpoint and bearer token are supplied together, a background exporter
persists validated receipts and checkpoints atomically with outbox publication.
The defaults for exporter retry wait (`1s`), idempotency retention (`24h`),
idempotency leases (`1m`), stream polling (`1s`), heartbeats (`15s`), stream
write deadlines (`5s`), revocation cursor retention (`24h`), and OPA HTTP
connection pooling (`32` per process) are all configurable via the settings
table above. Size replica pools against the database connection budget. These
are implementation bounds, not measured production capacity guarantees.

## Local policy administration (unreleased)

The optional runtime JSON field `local_policy_key` points to an ADR-0016
Ed25519 seed file (32 bytes), mode `0600`, in a private directory (`0700`). The
trusted API process reads it; never mount it into a browser, harness or console.
This setting is accepted only with environment `local` or `test`; production
startup rejects it. No key is automatically created on API startup. Protect and
back up the key separately from ordinary source/configuration files.

Enabling it switches the runtime to verified per-artifact OPA evaluation and
mounts the [policy administration API](contracts/policy-administration.md).
Existing policy records must be signed by that development key; old fixture
signatures are not silently trusted. Use the protected [operator bootstrap command](operations/bootstrap.md).
OPA must expose its management API privately to AG, and the HTTP body limit must
allow the chosen base64-encoded artifact size. Other listeners/clients should
not have OPA write access. Key replacement is an operator maintenance operation;
this RC does not supply automatic online key rotation.


The same local profile mounts registry creation/version registration, editor,
role mappings, OPA configuration, and authorized Run listing. Runtime fields
`role_mappings_mode` and `integrations_mode` each select `file` (default) or `api`;
API mode requires provisioned database revisions and has no file fallback.
`opa_allowed_origins` is a deployment-owned list of exact HTTP(S) origins.
`opa_secret_files` maps protected reference aliases to private token files.
Both are fixed at startup; API edits select only allowed origins/references.
See the [managed field catalog](contracts/managed-configuration.md) and
[operator guide](operations/bootstrap.md) before changing ownership modes.
