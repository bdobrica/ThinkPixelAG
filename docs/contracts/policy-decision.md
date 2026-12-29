# OPA Policy Decision Contract

## Versioning and entry point

The frozen integration-RC contract version is `thinkpixelag.authorization/v1alpha1`. The existing wire identifier is retained for compatibility; the freeze does not rename it to v1. See the [RC contract freeze](compatibility.md). The Rego entry point is `data.thinkpixelag.authorization.decision`. Unsupported versions, missing fields, unknown output fields where strict decoding applies, or invalid types produce a deny/error outcome.

## Input

```json
{
  "contract_version": "thinkpixelag.authorization/v1alpha1",
  "decision_id": "opaque-uuid",
  "request_time": "2026-08-10T12:00:00Z",
  "subject": {
    "principal_id": "principal-opaque",
    "tenant_id": "tenant-opaque",
    "principal_type": "human|workload|gateway",
    "roles": ["agent-invoker"],
    "authentication_methods": ["oidc"],
    "issuer": "configured-issuer-id"
  },
  "action": "runs.create",
  "resource": {
    "type": "agent",
    "id": "production-incident-investigator",
    "tenant_id": "tenant-opaque",
    "attributes": {}
  },
  "agent": {
    "id": "production-incident-investigator",
    "version_digest": "sha256:...",
    "risk_class": "medium",
    "owner": "sre-platform",
    "approved": true
  },
  "requested_constraints": {},
  "authority_constraints": {},
  "security_state": {
    "global_epoch": 12,
    "tenant_policy_epoch": 7,
    "tenant_revocation_epoch": 9,
    "agent_revocation_epoch": 3,
    "age_seconds": 2,
    "freshness_max_age_seconds": 30,
    "has_gap": false,
    "authoritative": true
  },
  "context": {
    "request_id": "opaque-uuid",
    "source_workload": "optional-bounded-id"
  }
}
```

The service constructs input exclusively from verified identity, normalized request fields, authoritative records, and bounded deployment context. Roles are advisory claims mapped through trusted configuration, not raw token values blindly accepted. Raw access tokens, objectives, arbitrary run inputs, secrets, and unrestricted headers are prohibited.

Each action defines a JSON Schema-compatible resource and constraint shape. Unknown action/resource combinations deny. Arrays are de-duplicated and deterministically sorted before hashing; strings and maps have explicit size/depth/count limits.

## Output

```json
{
  "contract_version": "thinkpixelag.authorization/v1alpha1",
  "decision_id": "opaque-uuid",
  "allow": true,
  "reason_codes": ["agent.invoke.allowed"],
  "resolved_constraints": {},
  "obligations": [],
  "decision_ttl_seconds": 10
}
```

- `decision_id` must equal input.
- `allow` is mandatory; absence is denial.
- `reason_codes` contains one or more registered, stable, non-sensitive codes and is bounded in count/length.
- `resolved_constraints` is mandatory for admission/allocation and must be equal to or stricter than every `authority_constraints` ceiling. The Go domain validates non-expansion independently of Rego.
- `obligations` is a bounded list of typed obligations understood by the service. Unknown mandatory obligations deny; the service never silently ignores them.
- For `resources.meter`, `budget.pause_on_exhaustion` directs an exhausted run
  into the governed extension workflow. `budget.fail_on_exhaustion`, an absent
  disposition, or unrecognized optional advice selects conservative terminal
  failure. The baseline pauses low/medium-risk runs and fails high/critical-risk
  runs.
- `decision_ttl_seconds` is nonnegative and capped by deployment, identity, policy, and revocation freshness. Zero disables ALLOW caching and is mandatory for high-risk writes.
- `freshness_max_age_seconds` is injected by the application from the classified
  operation bound. It is zero for authoritative decisions and is never accepted
  from a caller. Cache TTL uses its remaining budget after conservatively
  rounded monotonic `age_seconds`.

## Action risk and least-privilege roles

The action catalog is closed. The service classifies unknown actions as
`privileged_write`, and the baseline policy denies them. High/critical agent
operations are promoted from `normal_write` to `privileged_write`. Roles do not
inherit from one another, and holding one administrative or service role grants
no action assigned to another role.

| Action | Resource | Risk | Required role |
|---|---|---|---|
| `agents.list` | catalog | `low_read` | `agent-invoker` |
| `agents.describe` | agent | `sensitive_read` | `agent-invoker` |
| `runs.create` | agent/version | `normal_write`; `privileged_write` for high/critical agents | `agent-invoker` |
| `runs.read`, `runs.events.read` | run | `sensitive_read` | `agent-invoker` |
| `runs.signal`, `runs.cancel` | run | `normal_write` | `agent-invoker` |
| `runs.claim`, `runs.heartbeat`, `runs.start`, `runs.complete`, `runs.fail` | run lease | `normal_write`; `privileged_write` for high/critical agents | `trusted-workload` |
| `tools.authorize` | Run and exact tool operation projection | `privileged_write` | `trusted-tool-authorizer` |
| `resources.meter` | run | `privileged_write` | `trusted-meter` |
| `resources.settle` | reservation | `privileged_write` | `trusted-settler` |
| `revocations.reconcile` | revocation state | `privileged_write` | `trusted-gateway` |
| `resources.extend` | envelope | `privileged_write` | `resource-admin` |
| `agents.manage`, `versions.approve`, `versions.pin`, `versions.rollback` | registry/version | `privileged_write` | `registry-admin` |
| `policies.manage`, `policies.activate` | policy | `privileged_write` | `policy-admin` |
| `revocations.manage`, `revocations.create`, `revocations.lift` | revocation | `privileged_write` | `revocation-admin` |

The current HTTP mapping is likewise explicit: `/v1/agents` and
`/v1/runs/...` use caller actions, `/v1/trusted/runs/.../usage` uses
`resources.meter`, `/v1/trusted/reservations/.../settle` uses
`resources.settle`, `/v1/trusted/revocations/...` uses
`revocations.reconcile`, and each `/v1/admin/...` route uses its corresponding
resource-, registry-, policy-, or revocation-administration action. Operational
probes remain outside this protected action catalog as documented in the
architecture.

Trusted worker and metering actions additionally require
`subject.principal_type` to be `workload`; revocation distribution requires
`gateway`. A service-role string on any other principal type, or a certificate
without the action's exact role, is denied. The authenticated principal is supplied by the
[`thinkpixelag.workload-identity/v1`](workload-identity.md) boundary.

## Reason-code registry

Codes use `domain.subject.outcome` and reveal no hidden tenant/resource existence. Initial families are:

- allow: `agent.discover.allowed`, `agent.invoke.allowed`, `run.access.allowed`, `workload.operation.allowed`, `governance.operation.allowed`;
- deny: `identity.invalid`, `tenant.mismatch`, `resource.not_visible`, `agent.not_approved`, `agent.revoked`, `principal.revoked`, `policy.revoked`, `security_state.stale`, `security_state.gap`, `constraint.expands_authority`, `approval.required`, `action.not_permitted`, `contract.invalid`;
- service errors exposed externally map to a generic policy-unavailable problem; sensitive internal reason detail remains in protected telemetry/evidence.

Adding/removing/changing semantics of a code requires contract review. Clients must make control decisions from HTTP status/schema, not parse human text.

## Constraint narrowing

For numeric maxima and deadlines, resolved output must be no greater/later than authoritative ceiling. For allowlists it must be a subset. For delegation depth it must be no greater than parent remaining depth and approved version ceiling. Omitted policy output cannot widen a value; the Go resolver takes the intersection/minimum and rejects incompatible units or unknown dimensions.

For `runs.create`, omitted caller constraints mean an empty restriction map,
not absence of governance limits. The service intersects deployment ceilings
with the selected approved manifest limits before evaluation. The active tenant
policy may narrow them. A policy response may omit dimensions; Go restores those
from the effective authority/caller intersection before returning or persisting
an allowed decision, including on a cache hit. Explicit policy expansion is an
error, even though a caller request above a ceiling is clamped to that ceiling.
Unknown caller/output dimensions without an authoritative ceiling are rejected.
Admission with no authoritative constraints is unavailable, not unbounded.
Numeric decoding preserves exact JSON numbers through OPA and cache reads.

This is root admission. Parent reservation availability and structural limits
continue to be checked transactionally by child allocation; this change neither
adds a child-admission endpoint nor grants authority to absent resource dimensions.
Other action inputs can contain non-ceiling operation arguments and retain their
existing action-specific validation.

## Failure matrix

| Condition | Result |
|---|---|
| explicit valid `allow: false` | deny with registered safe reason |
| OPA timeout/unavailable | deny protected operation; emit metric/sanitized evidence |
| no active/fresh verified bundle | deny; readiness false for protected traffic |
| malformed input generated by service | internal contract error and deny |
| malformed/mismatched output | deny and security/operational alert |
| stale/gapped revocation state | deny when action freshness contract is unmet |
| constraint expansion | deny even if policy says allow |
| unknown obligation/action/resource/dimension | deny |

## Decision record

Persist or export decision ID, time, principal/tenant opaque IDs, action, resource type/opaque ID, policy bundle digest/version, applicable epochs/freshness, allow/deny, reason codes, resolved-constraint digest, input digest, duration, cache status, and error category. Do not persist raw input, tokens, objectives, arbitrary request context, or secrets.

## Required policy tests

Golden tests cover every action's positive and negative path, tenant isolation, invisible resource, principal/agent/version/skill/tool/policy/global revocation, every freshness class, risk escalation, approval requirement, caller constraint narrowing, parent non-expansion, missing/unknown/malformed fields, output ID mismatch, unknown obligation, timeout, stale bundle, and deterministic decisions for normalized equivalent input.

The managed-configuration actions `role_mappings.read/manage` and
`integrations.read/manage` are explicitly assigned to policy-admin by the RC
baseline. Their decisions require live authority; read actions are sensitive
reads and management actions privileged writes. API-managed mapping revisions
are included in administration resource attributes alongside effective roles.
