# Milestone 2 homelab deployment

Deployed on 2026-12-29 to the ARM64 K3s `v1.36.4+k3s1` homelab from
`54900f7f4070a3c0b0267e8cc52a34b21266aa7e`, which includes the governed worker
and tool authorization HTTP APIs. PostgreSQL migrated to schema 23 before
the signed development policy and the approved Codex agent were bootstrapped.

| Artifact | Immutable digest |
|---|---|
| `quay.io/bdobrica/thinkpixelag`, tag `milestone2-54900f7f4070` | `sha256:624ed7f9a2e16fe818e173ec453ad7152e23ffe26fe1db8200fb4fd43e4a0b79` |
| Linux AMD64 manifest | `sha256:33b656a2bd56eff268e8b5d97a7a414a5f423d8fab40c97ce2a11ce0908f07a7` |
| Linux ARM64 manifest | `sha256:ba0f4f60bbc1aae27c7a8ad93f1385dfa6f2fdb8d862ef73b878b8d6d9606644` |

Both platforms have BuildKit SBOM and provenance attachments. Trivy 0.69.3
reported zero HIGH or CRITICAL findings on both platform manifests with the
database fetched on 2026-12-29. `make verify` passed using isolated Docker
PostgreSQL and OPA, including the Go vulnerability gate, unit and race tests,
31 Rego tests, PostgreSQL integration and end-to-end gates, and the restricted
container smoke. This Quay build has unsigned BuildKit provenance.

## Installed services

- `thinkpixel-ag` runs one AG replica, one PostgreSQL StatefulSet, one OPA
  replica and private OIDC discovery. AG's user API is on ClusterIP TCP 8080.
  The operator smoke accessed it through a loopback Kubernetes port-forward.
- AG's trusted listener is `thinkpixelag.thinkpixel-ag.svc.cluster.local:8443`.
  The TG authorization URL is
  `https://thinkpixelag.thinkpixel-ag.svc.cluster.local:8443/v1/trusted/tools/authorize`.
  TG uses `tg-seam-b` for the client certificate and key and `ag-server-ca` for
  the server root in `thinkpixel-tg`. Cert-manager issued the certificates in
  their respective namespaces. Policy activation is `stable` version `1`.
- The AG database and signing key have separate, USB-backed `local-path` claims
  with retained volumes. The ZFS provisioner had no imported SSD pool. The
  migration Job polls for an authenticated TLS database connection before
  executing migrations. `OnRootMismatch` preserves the private policy key mode
  across mounts of the signing volume.
- The deployment uses the local software signing profile and an operator-held
  issuer key. The OIDC service serves discovery and JWKS. Operator files and
  staged manifests reside under `~/.local/state/thinkpixel-ag` on the homelab
  control-plane host. Audit and outbox records are retained in PostgreSQL.
  Independent evidence delivery and high availability were outside this deployment.

## Live checks

AG returned 200 from `/livez` and `/readyz`. It rejected an unauthenticated caller,
an unauthorized agent-version override, and a TLS connection missing its worker
certificate. The operator smoke admitted a Run, replayed admission and targeted
claim exactly, and started, renewed and completed that Run through the trusted
worker API. The first attempt encountered transient timeouts and was cancelled
through the caller API. The fresh Run used bounded retries with the same
idempotency key for each worker mutation.

Native Codex tool calls through TG reached AG over mTLS during the fresh Run.
AG allowed `github.pull.get@1.0.0` for the one configured scratch pull request
and denied `github.pull.comment@1.0.0`. TG and AG correlated both decisions.
The final read reached TG's credential check and returned `credential_unavailable`.
Codex received `authorization_denied` for the comment. AG verified the matching
audit and outbox rows in PostgreSQL. A read authorization on the completed Run
returned `run_inactive`.

| Tool decision | AG evidence reference |
|---|---|
| Pull request read allowed | `01a2c0fb-e976-78b1-aea1-8cf00994370f` |
| Pull request comment denied | `01a2c0fb-e9bd-7f37-a639-ca01761f3c05` |
| Read denied after worker completion | `01a2c0fd-5f63-747f-a126-d3b7cc3eea48` |

The test tenant's policy limits the gateway to the read tuple. Live GitHub
execution requires a scratch-scoped provider credential. AR execution, LLMGW
routing and sandbox destruction/resume are outside this deployment smoke.

## AR worker handoff preflight

The AR worker presents `spiffe://thinkpixel.test/ar` to AG's trusted listener.
Cert-manager issues `thinkpixel-ag/ar-seam-a` from the AG client issuer. The
operator mirrors the leaf certificate, private key and CA as `tls.crt`,
`tls.key` and `ca.crt` in `thinkpixel-ar-m1-control/ar-seam-a`. Refresh that
mirror before a rerun if cert-manager has renewed the source. These files
belong to the trusted AR operator or controller. The Kata guest does not need
them. The operator can port-forward `service/thinkpixelag` port 8443 on
loopback and retain the TLS server name
`thinkpixelag.thinkpixel-ag.svc.cluster.local`.

AG rejected a TLS connection missing the client certificate. The issued AR
certificate then claimed probe Run `01a2c119-d019-7cb8-829d-b31b39e4ea3b` as
worker `01a2c0e9-0636-75d2-bc39-2d0d23082c6e`. The response contained the
resolved version and image digests, approval and admission decision IDs,
deadline, and grants of `10000` `llm_tokens` and `2` `tool_calls`. AG recorded
the claim as `01a2c119-dbef-74f9-a612-a8a9079d162e`. The caller cancelled this
preflight Run before any sandbox started.

AG registered and approved manifest
`sha256:4ca5bb5d63c7dd0f6fa2192f66fc08aee4b52af2fb58de3d31d2d8d74c956604`
for the ARM64 Codex guest image
`docker.io/library/thinkpixel-codex@sha256:66a8dee8fed1ac579149f0a30b0b54763405c82370e371a227068261e50ebcb9`,
the `gpt-6-luna` model alias, and both GitHub tools. The approval committed as
`01a2c11d-a7ed-7417-a9ff-79996dc8dcf8`. A transport retry of the registry
approval returned a state conflict. The operator verified the approved
decision in PostgreSQL before proceeding.

On 2026-12-29 AG validated, signed and activated policy `stable` version `2`,
digest `sha256:2c9a9ffe1faab6e2b053134cc04121114f61a9853eab933625ab88c61d470914`.
It allows the new version to read the designated scratch pull request when
requested by the TG principal for the admitted caller and claimed AR worker.
This activation denies comments. Candidate read and write policies each
passed 12 isolated OPA evaluations. The comment variant additionally binds
one Run UUID, the exact TG argument and resource digests, and the reviewed
`bounded_write` and `non_retryable` classifications.

A disposable HTTPS preflight under the AR worker identity admitted, claimed,
started, renewed, and completed Run `01a2c122-833b-769a-b083-eece85a12dfa`.
TG's modern Streamable HTTP client completed the scratch PR read through the
live GitHub credential relay and received a denial for the comment. AG matched
the following decisions to its audit and outbox records during the active lease.

| Outcome | TG invocation | AG decision |
|---|---|---|
| Read allowed | `01a2c124-65e1-7541-a0f3-74996339fe60` | `01a2c124-66c2-70cd-9e57-86449d7971e0` |
| Comment denied | `01a2c124-69d0-77ad-bccb-f66e6cc12c76` | `01a2c124-69e0-765a-a2fe-9f6f879be86a` |

The operator drove the preflight worker while TG tested its HTTP transport.
Codex 0.180.0's native HTTP discovery omitted the routing headers expected by
TG. The bridge-enabled guest uses stdio for Codex and HTTPS for TG.

## Bridge-enabled suite profile

AG approved manifest
`sha256:211dfb4722b5c30512b8f16d434cd3b4ae8cbac87426451ca8a65a284ca33b47`
as `01a2c127-b74e-7075-a854-f402ea22a676`. It pins the ARM64 image
`docker.io/library/thinkpixel-codex@sha256:fcb003c9f296da6e02facf75f201033e0c29fc1c2260eadaad094966c33d6813`,
the `gpt-6-luna` alias and both GitHub tools. AG reloaded its demo runtime
configuration and verified the signed read-only scratch policy at `stable`
version `3`, digest
`sha256:b6fe3da81f20216bf0c2eb436958b13bb04ca924f2c628dc31e04b319d461d45`.

AG claimed and cancelled probe Run `01a2c128-3f62-7dce-ac1e-b08c4c8c03ee`.
The claim pinned the bridge image and approval, granted exactly two tool calls,
and carried a 300-second deadline from admission. This demo manifest relies on
LLMGW's authenticated model, expiry and rate limits for model access. The
cumulative token grant is omitted for this exact caller and manifest because
LLMGW does not enforce a cumulative token ceiling. Older approved versions
retain their manifest's 10,000-token ceiling. Four isolated OPA evaluations
verified the admission guard for the scoped and existing versions and its
denials for an unrelated caller or manifest without a token ceiling.

## First suite attempt

AR claimed and started Run `01a2c131-6c7a-7d04-8d58-9a1ec47a0767` in a Kata
sandbox. LLMGW served three model requests. AG activated the exact-Run scratch
comment policy as `stable` version `4`, digest
`sha256:85df994574501076397b89403752d5fb8da56fbd2f79a9a7677043a188e281f0`.
TG's read invocation reached its ledger, with no tool authorization at AG's HTTP handler,
and the GitHub relay confirmed no comment. A worker heartbeat timed out, and
the worker's fail response was also lost. AG recorded terminal `FAILED` as
event `01a2c134-5aa4-7b76-b034-c9d33af312f5` and cleared the lease. AR
removed the failed Kata sandbox and retained the Session and workspace.

OPA was rescheduled alongside AG on `k3spi-01`. AG's signing volume stays on
that node, and its PostgreSQL volume stays on `k3spi-02`. The signed policy
loaded and answered the authenticated status request after the OPA rollout.
AR added bounded retries reusing the original worker idempotency key.

The next Kata attempt used a fresh Session and Run
`01a2c138-ae1d-72b7-ad38-4f10cfef8bb4`. AR claimed and started it, and AG
renewed its worker lease to the admission deadline at `09:59:07.096586Z`.
The live `stable` version `5` policy limited the comment to this Run. TG's
native read reached its ledger with the correct scratch projection, with no
tool authorization decision at AG. The operator closed the expired Run
through caller cancellation. GitHub still had zero matching canary comments.
AR reproduced the failure with the pinned Codex client and local stand-ins for
the provider and MCP. Codex emitted `environmentId` and `mcpAppUi` in its MCP
lifecycle item. AR's strict decoder rejected those fields and interrupted the
guest stream before the TG request could progress to authorization.

A separate instrumented read-only bridge Run
`01a2c13f-8daf-79d7-929e-8ac67dde4771` found an independent timeout. AG
committed allow decision `01a2c140-975f-7fad-84b1-9b7d7d603cda` and its
outbox event, but TG's three-second transport deadline expired. A direct
authorization-only request using the same scope then received allow decision
`01a2c141-b5a1-76da-8490-1194fe406cb7` in 66.7 ms. The caller cancelled
the diagnostic Run after its lease expired. TG aligned its transport timeout
with the published tool's five-second deadline.

AG approved the event-decoder fix image
`docker.io/library/thinkpixel-codex@sha256:4efcb59b6b44ab0eeb00a943761db7e55586c379594d6abfcc4ae708cfb33c8a`
as manifest
`sha256:cf042e37de0b46f45b7ad37eda4a2d728706151bc6cffe5b53842a394038528c`
with approval `01a2c143-4f70-7014-9d6d-77c4e30162f4` and the same two-call,
300-second envelope. Signed read-only policy `stable` version `6`, digest
`sha256:63590c193ce7a2def06d73f0b0cc3da7281554bebc6151bb4432b9dc2286fb03`,
scoped admission and read access to that approved manifest.
