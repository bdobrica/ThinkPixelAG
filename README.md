# ThinkPixelAG

ThinkPixelAG is the agent governance and lifecycle control plane for the modular
ThinkPixel platform. It owns durable agent and Run authority: registration,
admission, policy decisions, resource envelopes, approvals, revocation, and
governance evidence. It does not execute agent logic or broker model and tool
credentials.

The service is independently deployable. Integrations with other ThinkPixel
components use replaceable adapters and versioned contracts; they are not
in-process dependencies. See [ALIGNMENT.md](ALIGNMENT.md) for the repository's
ownership and integration boundaries.

## Status

The `0.1.0-rc.3` integration candidate targets governed end-to-end operation with
ThinkPixelAR, ThinkPixelTG, and ThinkPixelLLMGW. Its frozen contracts are OpenAPI
`0.1.0-rc.1` (with additive governed worker and tool authorization seams) and
policy `thinkpixelag.authorization/v1alpha1`. The
[qualification index](docs/evidence/README.md#candidate-rc3) records tested
source/images, zero-finding scans, homelab cross-component verification, recovery
scope, and publication status.

Production capacity and HA scenarios remain
[explicitly deferred](docs/adr/0012-integration-rc-qualification-deferrals.md). The
[measured operating envelope](docs/operations/capacity.md) is separate from
production targets. The candidate includes governed AR worker and TG tool
authorization mTLS seams, full env-var and config-file deployment configurability,
operator bootstrap, policy/role/OPA management, dynamic harness guidance, and an
optional console. Production provider ceremonies remain outside the qualified
scope. See the [capability guide](docs/operations/integrations.md) for current
integration boundaries.

## Quick start

Run the published `0.1.0-rc.3` multi-architecture image (`linux/amd64`, `linux/arm64`)
with its minimum dependencies (PostgreSQL 18.4, OPA 1.19.0, and schema migration):

**Docker Compose:**

```sh
docker compose -f deploy/quickstart/compose.yaml up --detach --wait
curl -i http://127.0.0.1:8080/livez
curl -i http://127.0.0.1:8080/readyz
```

**Kubernetes:**

```sh
kubectl apply -f deploy/quickstart/kubernetes.yaml
kubectl -n thinkpixelag-quickstart wait --for=condition=complete job/thinkpixelag-migrate --timeout=120s
kubectl -n thinkpixelag-quickstart port-forward svc/thinkpixelag 8080:8080
```

`/livez` returns `200 OK`; `/readyz` fails closed (`503`) until an active policy
is bootstrapped. Configure AG through [deployment.json](deploy/quickstart/deployment.json)
(`THINKPIXELAG_CONFIG_FILE`) or `THINKPIXELAG_*` environment variables (see the
[configuration reference](docs/configuration.md)).

For a complete local walkthrough with OIDC identity, operator bootstrap, policy
promotion, and optional console, follow [docs/quickstart.md](docs/quickstart.md)
or [deploy/quickstart/README.md](deploy/quickstart/README.md). Choose the
[local sandbox or team Kubernetes PoC](docs/examples/README.md), then use the
[operations guide](docs/operations/README.md) for production deployments. The
[changelog](CHANGELOG.md) records the current candidate and changes.

## Key concepts

- Verified identity and policy establish authority; request content, Skills,
  Workspace membership, memory, model output, and guardrail results cannot
  enlarge it.
- PostgreSQL is authoritative. Valkey is an optional, disposable accelerator
  and cannot create an allow, advance an epoch, or expand a balance.
- Agent versions are immutable, content-addressed artifacts with separate
  approval and revocation state.
- Run admission persists a governed version resolution and resource envelope;
  untrusted runtimes may enforce or narrow that authority but cannot expand it.
- Resource reservation, metering, settlement, and reclaim preserve capacity
  transactionally and emit correlated governance evidence.
- Revocation decisions are ordered, resumable, epoch-bound, and subject to
  operation-specific freshness limits.

## Documentation

- [Design documentation index](docs/README.md)
- [OpenAPI 3.1 contract](api/openapi/thinkpixelag.yaml)
- [System architecture](docs/architecture/system.md)
- [Domain and lifecycle contracts](docs/contracts/domain-model.md)
- [Resource accounting contract](docs/contracts/resource-accounting.md)
- [Revocation and freshness contract](docs/contracts/revocation.md)
- [Threat model](docs/security/threat-model.md)
- [Configuration reference](docs/configuration.md)
- [Deployment guidance](deploy/README.md)

## Repository layout

```text
api/          public API schemas
cmd/          service and migration commands
internal/     domain, application, ports, and adapters
migrations/   PostgreSQL migrations
policies/     Rego policy and tests
deploy/       deployment assets and guidance
docs/         durable architecture, contracts, security, and operations docs
test/         integration, contract, security, and end-to-end tests
```

## Platform and support

See the [platform composition](docs/architecture/platform-composition.md) for
intended cross-component integrations and [ALIGNMENT.md](ALIGNMENT.md) for AG
ownership. This is a development/integration candidate with best-effort
maintainer support; it does not carry a production availability SLA. Report
non-sensitive, reproducible defects through the repository issue tracker.
Security assumptions and outstanding qualification are recorded in the
[threat model](docs/security/threat-model.md) and [release risk review](docs/security/qualification.md).

## License


Licensed under the terms in [LICENSE](LICENSE).
