# Governed runtime HTTP seams

Both seams are mounted on the existing [trusted mTLS listener](../operations/http-server.md).
Register the worker and tool gateway as tenant principals and bind their
certificate URI SANs to `trusted-workload` and `trusted-tool-authorizer`,
respectively. The bindings are the service audience for these routes. The
worker actions have independent policy names so a tenant can restrict each
deployment's claim, heartbeat, start, completion and failure authority.
[OpenAPI](../../api/openapi/thinkpixelag.yaml) defines the wire shapes.

## AR worker

1. The caller admits the Run with `POST /v1/agents/{agent_id}/runs` using its
   own bearer token. It supplies the returned Run ID to AR as `external_run_id`.
2. AR sends `POST /v1/trusted/runs/{run_id}/worker/claim` with `{}`. AG claims
   only that admitted Run. The response includes the resolved version digest,
   pinned image digest, immutable admission decision and approval references,
   policy-narrowed constraints, granted resources as exact decimals, Run
   deadline, worker identity, and lease ID, fence and expiry.
3. AR posts to `worker/start`, then renews via `worker/heartbeat`. Both use
   `{"lease_id":"<id>","fencing_token":1}` with the returned identity. AR
   finishes via `worker/complete` or `worker/fail` with the same proof.
   AG matches the proof to the authenticated worker and current lease.
   Leases last up to 60 seconds and never extend past the Run deadline.
   AR must stop forward work when its authority expires or heartbeat fails.
4. To continue a Session after losing its sandbox, admit a second Run under
   the same approved version and give AR the new ID. Targeted HTTP claim
   supports the `ADMITTED` state, including an expired claim before start.

Supply one `Idempotency-Key` per mutation, including claim and heartbeat. AG
binds it to the tenant, worker, operation, Run ID and submitted lease proof.
Successful outcomes are replayed for 24 hours, including terminal outcomes and
original expiry timestamps. A replay describes the established result and can
carry a lease whose expiry has elapsed. Changed content under the same key
returns `409`. Unknown or foreign-tenant Runs return `404`. Expired,
superseded, or mismatched leases and inactive states return `409`. Current
policy or revocation can deny a retry. The worker lifecycle event, outbox row
and successful replay response commit together.

## TG tool authorization

Configure TG's full URL as `/v1/trusted/tools/authorize` on the trusted
listener. The media type profile is `tg.ag.authorization/v1alpha1`. Set TG's
policy profile to AG's policy channel, typically `stable`, and its policy
version to the active AG policy activation number as a decimal string.
The TG context identifies the AG tenant, Run initiator principal, agent,
resolved version digest, Run and claimed worker principal. TG supplies context
from its authenticated invocation boundary. AG compares those bindings to
the current Run and lease and checks applicable live revocations.

OPA receives `tools.authorize` with the authenticated TG workload as the
policy subject. Its Run resource attributes include `tool_id`,
`tool_version`, `operation`, `connector_type` and `resource_projection`.
The projection is the sorted list from TG of `field:<JSON value>` entries.
The input also carries the action list, risk, approval and retry modes, and
digests. A policy that checks `argument_profile` uses the TG invocation's
normalized wire value, currently `tg-cjson-v1`. The TG catalog exposes the
canonicalizer as `jcs-v1`. AG checks that the Run is `RUNNING` with a current
lease and unexpired deadline. It rechecks Run, policy and revocation authority
after OPA before returning an allow. AG scopes the decision to the requested
actions and resources and bounds its expiry by the requested duration, lease
expiry and Run deadline. The default validity ceiling is five seconds. A
deployment can configure a ceiling from one millisecond through thirty
seconds for trusted TG requests with `risk=read` and `side_effect=false`.
All other requests retain the five-second ceiling. The [configuration
reference](../configuration.md#settings) lists the read TTL setting separately
from the HTTP, database and OPA timeouts.

The baseline denies tools. In the tenant's reviewed policy module, a rule
for a specific commenter can use this shape. Substitute the deployment's
tenant, approved agent and exact tool version and resource projection before
promoting it through the normal signed policy workflow.

```rego
allow_result := allow("workload.operation.allowed", 0) if {
    input.action == "tools.authorize"
    input.security_state.authoritative
    tenant_ok
    is_workload
    has_role("trusted-tool-authorizer")
    input.subject.tenant_id == "<tenant-uuid>"
    input.agent.version_digest == "<approved-agent-version-digest>"
    input.resource.attributes.tool_id == "github.pull.comment"
    input.resource.attributes.tool_version == "1.0.0"
    input.resource.attributes.connector_type == "github"
    input.resource.attributes.actions == ["pull.comment"]
    input.resource.attributes.resource_projection == ["repository:\"example/project\""]
    input.resource.attributes.approval_mode == "policy"
}
```

This profile authorizes entire operation tuples. Policy output with extra
constraints or obligations fails closed. An invocation that requires
approval returns a denial with `approval_required`. TG keeps ownership of
its credential and connector steps. AG commits the audit record and the minimized
`tools.authorization.decided` outbox event together. The decision ID
correlates both and is also returned as `evidence_ref`. The checkpoint `ag:v1:<sequence>:<security_epoch>:<tenant_policy_epoch>:<tenant_revocation_epoch>`
uses the existing AG revocation snapshot counters. The decision's
`revocation_epoch` is the snapshot's global security epoch.
