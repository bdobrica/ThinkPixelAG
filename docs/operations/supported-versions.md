# Supported Versions and Upgrade Policy

This matrix records tested integration-RC baselines, not all upstream-supported
versions or every production distribution. See [verification](../evidence/README.md#verification)
and [operational scope](../evidence/README.md#recovery) for evidence and limitations.

| Component | RC support baseline | Pinning rule | Support policy |
|---|---|---|---|
| Go | 1.26.12; builder `golang:1.26.12-alpine3.24` | `go.mod`, toolchain directive, builder image index `sha256:331a6c8bb44067c328e5bf9b1dece056b1583432ece8f14fd160166c12fc98ef`, CI | latest two Go minor releases only after tests pass; patch updates preferred |
| PostgreSQL | 18.4 (`postgres:18.4-alpine3.23`), locally tested on `linux/amd64` | Compose image index digest `sha256:996d0920e4ff9df1fc19dacb904492f3c1ec0ec1cc338f0ad7123be7731c5f5e` | no EOL major; upgrade one major at a time with restore/migration rehearsal |
| OPA | 1.19.0 (`openpolicyagent/opa:1.19.0-debug`), locally tested on `linux/amd64` | Compose image index digest `sha256:ec3c7a29a21ce96d71231cb4befa2561205fe84e5a2dc3cc46ac7bc8bd21b3a4` | policy bundle/decision contract versioned independently; patch/minor after conformance tests |
| Valkey | optional; 9.1.1 (`valkey/valkey:9.1.1-alpine3.24`), locally tested on `linux/amd64` | Compose image index digest `sha256:ee91f7a174ac4d6a6b0685b3a60e321f0a9dbbb691f9b0e285be2ba1d1be8328` | cache is disposable; no correctness migration dependency; support one tested major |
| Kubernetes | Kind v1.34.0 on AMD64 (historical install/lifecycle); K3s v1.36.4+k3s1 on ARM64 (retained runtime/recovery) | kubectl rendering tool pinned to v1.35.0; live K3s client matches server | These exact observed environments only; no claim that untested intermediate minors/distributions are qualified |
| OpenAPI | 3.1.x document | schema validation tool pinned | breaking API changes require a new API version; additive changes remain compatible |
| OCI runtime/platforms | distroless `static-debian13:nonroot`; `linux/amd64` local hardened container smoke; `linux/arm64` retained Kubernetes runtime smoke | runtime image index `sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5`; numeric UID/GID 65532 | qualification scope is platform-specific; runtime remains shell-free and non-root |
| Optional console | Python 3.13.15 on Alpine 3.24.2; FastAPI 0.141.1, Jinja2 3.1.6 | `console/Dockerfile` pins the image index; `console/requirements.txt` pins dependency hashes | separate component; one replica and transient sessions; update after console and per-platform image gates |
| Prometheus Go client | 1.24.1 | `go.mod` and `go.sum` | update after metric compatibility, race, and exposition tests pass |
| OpenTelemetry Go | 1.47.0 | `go.mod` and `go.sum` | API, SDK, and OTLP exporter remain on one tested release; update after export/propagation tests pass |

### Build and security tools

| Tool | Pinned version | Purpose |
|---|---|---|
| `govulncheck` | 1.6.0 | reachable Go and standard-library vulnerability scanning |
| `go-licenses` | 2.0.1 | application/test transitive license classification and enforcement |
| Redocly CLI | 2.3.0 | OpenAPI 3.1 validation through the exact-version Make invocation |

The isolated `tools/go.mod` and `tools/go.sum` are authoritative for Go tool
versions and checksums. Tool updates follow the same review and verification
policy as runtime dependencies.

## Dependency policy

- Direct Go modules and build tools are pinned; generated output records tool versions.
- Container base and test-service images are pinned by immutable digest for release builds.
- Updates run formatting, generation drift, unit/race, policy, integration, contract, security, and image tests appropriate to their blast radius.
- Critical exploitable security fixes are expedited. If no safe update exists, the affected feature is disabled or the release is blocked.
- Unsupported/EOL dependencies block a new RC unless an explicit, time-bounded security exception is recorded.
- Database schema rollout follows expand/migrate/contract; already shared migrations are never edited.
- Policy contracts carry an explicit schema version. The service rejects unsupported versions rather than guessing.
- API removal or semantic break requires a new `/vN`; deprecation includes telemetry, documentation, and at least one supported release window.

## Upgrade evidence

Every supported-matrix change records the old/new version, upstream notes reviewed, migration/rollback implications, exact verification commands, and artifact digests in the implementing commit or ADR.

Go 1.26.6 superseded the Phase 1 Go 1.26.5 pin on 2026-08-19 after the
vulnerability gate identified reachable standard-library advisories fixed in
1.26.6. Go 1.26.5 was originally selected on 2026-08-10 as the latest stable
patch listed by the official Go release history. The module/package checks and pinned builder passed
on `linux/amd64`; the distroless runtime passed non-root, read-only, health, build
metadata, and graceful-shutdown smoke tests. Subsequent Phase 8 multiarchitecture publication and ARM64 runtime evidence are
recorded in the [artifact and runtime evidence](../evidence/README.md#artifacts). On 2026-09-19, `kubectl version -o json` reported the
retained K3s client/server as `v1.36.4+k3s1`, platform `linux/arm64`.

The complete Phase 1 matrix and engineering foundation were reverified from a
clean clone of `147cbf4` on `linux/amd64`; see
[`phase-1-evidence.md`](https://github.com/bdobrica/ThinkPixelAG/blob/130fbd21ae27e72912174ce6d2c42fa0318a6989/docs/evidence/implementation/phase-1-evidence.md) for the environment, commands,
artifact identity, and declared later-phase qualifications.

The rc.2 console candidate replaces Python 3.13.12/Debian 12 with pinned
Python 3.13.15/Alpine 3.24. Runtime packaging tools are removed after dependency
assembly; application metadata remains for scanning. The old base failed the
HIGH/CRITICAL threshold; the updated AMD64 image passed preflight. Both final
platform image gates passed; exact results are in the [candidate inventory](../evidence/results/integration-candidate-rc2.json). This affects no AG
database migration or governance wire format; console restart requires login.
