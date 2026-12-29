# Local dependency stack and deployment boundary

The root `compose.yaml` provides the development-only dependency stack. Images
are pinned by immutable multi-platform digest: PostgreSQL 18.4 is authoritative,
OPA 1.19.0 evaluates policy, and Valkey 9.1.1 is an optional disposable cache.
It does not represent the production topology or production security settings.
For a runnable stack that also includes the published `0.1.0-rc.3` AG image and
migration Job (Compose and minimal Kubernetes), see [deploy/quickstart](quickstart/README.md).

```sh
make dev-up          # PostgreSQL and OPA; wait until healthy
make dev-smoke       # verify versions plus positive/negative authentication
make dev-status
make dev-down        # preserve the PostgreSQL named volume

make dev-up-valkey   # include optional Valkey
make dev-reset       # delete this Compose project's containers and volumes
```

All published ports bind only to `127.0.0.1`. PostgreSQL and Valkey use explicit
local-only credentials; Valkey persistence is disabled because it is never
authoritative. Copy `deploy/local.env.example` to the ignored root `.env` only
when a port is already occupied or isolated credentials need changing. Changing
PostgreSQL initialization values requires `make dev-reset`; that command
irreversibly removes the local database volume, but does not target other
Compose projects.

The OPA server intentionally starts without policies; approved bundle
provisioning is separate. A healthy OPA process is not evidence that an application policy is loaded.

Production Kubernetes assets live under `deploy/kubernetes`. The base is a
secure template, not a deployable environment: it uses a digest placeholder,
managed Secret references, separate migration credentials, and default-deny
egress. An environment overlay must replace the digest and explicitly allow
PostgreSQL, OPA, IdP, telemetry, evidence, signing, and optional Valkey
destinations. Optional HPA and Prometheus Operator resources are separate so
their CRDs are not mandatory. See the [production runbooks](../docs/operations/runbooks.md).

Production credentials must use managed secret delivery, dependencies must use
encrypted authenticated transport, and the local Compose file must not be
deployed to Kubernetes.
