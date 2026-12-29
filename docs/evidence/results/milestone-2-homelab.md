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

The mapper-fixed Kata guest reached AG for the exact native comment request
on Run `01a2c148-7722-775b-98ef-0cf82fed9667`. AG denied it under policy
version `7` as decision `01a2c14a-0e9a-79f7-a58b-e361f4f0b72d`. The policy
mistook the tool catalog's `jcs-v1` value for TG's invocation field, which
is `tg-cjson-v1`. The context digest and argument and resource digests all
matched. TG confirmed no provider attempt and zero canary comments. AG
recorded the Run as `FAILED` in event `01a2c14b-a32c-74bf-a94d-efcc71131a0c`.
The corrected policy accepted the observed wire profile in OPA and rejected
the catalog profile, another Run, a changed body, a changed resource digest,
and another agent version.

## Governed write

Worker response latency increased after the AG PostgreSQL checkpoint began
at `10:14:04Z`. A later forced checkpoint spent 31.887 seconds in progress,
including an observed `DataFileFlush` wait. The operator temporarily set the
homelab database's checkpoint interval to 15 minutes and ran that checkpoint
before the timed suite. PostgreSQL kept `fsync`, `full_page_writes`, and
`synchronous_commit` enabled. Preflight Run
`01a2c14f-000a-72de-a3f9-19a97b896b97` completed, with five successful
heartbeats and worker response times from 49.5 ms to 2.168 s.

AG admitted the write Run `01a2c150-93b7-77b6-8355-185228058f06` under
`stable` version `7`, then signed and activated version `8`, digest
`sha256:d08f302d33c416cace63a5f4906f0b34b38a51a5d528dc2aeee12018e177dacf`.
That activation permits the exact scratch comment only for the write Run.
TG sourced the live version from a private override for that Run. The worker
claim retained its original version `7` admission evidence.

TG invocation `01a2c152-2bdc-7cf4-a88b-1540d79f7771` matched AG allow
decision `01a2c152-3b4c-77a5-b53a-ba793a9921ab` and its outbox record.
GitHub returned 201, request `C497:B7E0A:1D7D4E4B:2D01D3D8:6B3389C9`,
and a separate GitHub query found exactly one matching
[scratch PR comment](https://github.com/bdobrica/thinkpixel-tg-demo-scratch-20261229/pull/1#issuecomment-8182285115).

AR observed Codex's task completion in the guest, while the host did not
receive the fenced terminal turn needed to persist a continuation checkpoint.
The AG deadline and lease expired together at `10:25:13.151680Z`. The caller
cancelled the Run after expiry, and TG returned the provider relay to read-only
mode. The confirmed comment remains the single provider effect.

AR identified the original Session as `01a2c14b-c216-7210-a47d-f6297395b946`
and the write Execution as `01a2c151-58d8-7fab-9a3a-a23273fed937`.
It verified that sandbox `01a2c151-5bc9-7786-9317-496984a30def` and Kata Pod
`ce112abf-b5bb-4ade-a513-b6944ef48d72` were removed. The Session remained
`DEGRADED` without an eligible checkpoint or retained vendor state. Its
per-Execution LLMGW key was disabled after four real model responses.

The separate read-only Session `01a2c155-9a29-7715-8590-7e411a157e08`
started under AG Run `01a2c157-b922-7b0d-982b-0f91cd765c6f`. It exercised a
local workspace read without invoking TG. The host missed the terminal turn
again, and AG recorded `FAILED` as event
`01a2c15c-1c39-782f-92d5-ee0c9f8cfe47`. No resumed Run was admitted for that
Session.

Diagnostic Run `01a2c160-f717-7c43-af05-c879df4ad747` used read-only
`stable` version `9`. TG invocation `01a2c161-fb8b-7d78-bac8-33ab599040f1`
matched AG allow `01a2c162-0ac1-72f0-aad2-e8be2445bd6f` and its outbox row.
GitHub returned 200 for the read. The guest observed completion and AR sent
STOP. AR traced the failed checkpoint to capture drain timing around export.
The diagnostic Run ended `FAILED` with no checkpoint. Version `9` removed
the old Run-specific comment rule from the active policy.

After fixing capture drain and export ordering, AR rebuilt the pinned guest
as `docker.io/library/thinkpixel-codex@sha256:287ca588da2bad71db1dfdaa768bca4a6b4c90fe5a4aa18327277f2bbdc1d70c`.
AG approved manifest
`sha256:75a9117ff9541c30a2f66305fde8a2261fceb87e006a90084fc7036fa75ceff2`
as `01a2c165-ff5f-72f0-ac89-1db3a62f93b3`. Signed `stable` version `10`,
digest `sha256:7065cc434e5fba9327c086042bca940bac920c7f1239f76dd64e2344cb344492`,
authorizes only the scratch read.

## Separate read-only continuation

An initial v10 admission ended before sandbox creation after AR lost an
LLMGW key mint response. AR found and disabled the unused key. AG cancelled
that Run. On the fresh Session `01a2c16a-e346-7dd4-8bbd-baf675e1d0f2`,
AR claimed Run `01a2c16b-d342-7c53-baf5-7a2455a2d39f`, and Codex completed
the live scratch PR read. TG invocation `01a2c16d-c075-7b82-b9f5-14502282b523`
matched AG allow `01a2c16d-d009-7a01-a6bd-5578c597bba3` and its outbox row.
GitHub confirmed the read as request `C47F:177B:5CA76D9:8E497C7:6B3390D9`.
AG recorded `COMPLETED` at `10:52:19.070640Z`.

AR suspended the Session at signed checkpoint
`01a2c16d-f718-7631-bb81-8066c4ef1e8c`, manifest digest
`sha256:80d37726a2f3518cffb626e2824d32844de6e4a42eb63962d4b6d4cd7e3e108c`.
AR verified deletion of the original sandbox and Kata Pod
`26957556-2f14-4f8c-ba68-8682d43cbbd5`. The saved Codex thread is
`01a2c16d-a0e1-7d30-82b4-8737d7609a42`.

AR verified the restored workspace file and Codex thread from that signed
checkpoint in an offline, deny-all probe. The same Session returned to `IDLE`
at version `7`, and AG admitted Run `01a2c170-4836-7be1-8834-4275b7223a15`
with the same approved manifest under read-only activation `10`. The operator
temporarily extended the checkpoint interval to 20 minutes during the offline
restore so the scheduled flush would land after the resumed Run's deadline.

AR started Execution `01a2c170-d456-7c23-98fe-665e523ea8a0`, generation `2`,
in the existing Session using a distinct Kata pod
`1fc402eb-de82-4ad3-be33-c75cf45f8151`. An independent cluster query verified
the replacement running and the prior pod absent. The resumed Codex thread
matched the checkpoint. The live `/workspace/context.txt` digest matched
`sha256:28830b24aa7d212fa2ba0aabd77ff693f1cdd654df7af3be39bc8145902b4d79`,
and the new execution-scoped LLMGW key served real model responses.
The host did not receive a terminal turn after the local-command sequence.
AG recorded the resumed Run as `FAILED`. The replacement, same thread and
workspace recovery were verified during live execution.

A final no-shell control, Run `01a2c177-3870-73c1-8143-13f25debc4bb`,
also lacked a fenced terminal turn and checkpoint. AG recorded a scratch
read allow, `01a2c178-5567-7125-abfe-132ec79353d2`, and its outbox event.
TG's authorization ledger write timed out before it called GitHub for that
invocation. The earlier confirmed read and the single comment are the
attributable provider evidence.

The authorized comment, physical sandbox deletion, and checkpoint-based
continuation were each observed. The comment-producing Session itself could
not be resumed through AR's normal API because it had no signed checkpoint.

## Lab closeout

All demo Runs are terminal. The comment Run ended `CANCELLED`. The read-only
continuation pair ended `COMPLETED` and `FAILED`, and the final no-shell
control ended `FAILED`. AR verified that the disposable Kata pods and the
offline restore pod were absent and that the execution-scoped LLMGW keys had
been disabled. TG removed its transient relay, credentials and policy
override. Its final GitHub query found one matching canary, comment
`8182285115`.

The operator removed the temporary checkpoint setting. PostgreSQL reported
its original 300-second default and kept `fsync`, `full_page_writes` and
`synchronous_commit` enabled. AG, OPA, identity, TG, and both PostgreSQL
instances were all Ready. AG remained on signed read-only activation `10`.

The AR runner is documented in `ThinkPixelAR/cmd/thinkpixelar/README.md`
under Governed demo. TG records the provider and relay evidence in
`ThinkPixelTG/docs/homelab-deployment-evidence.md`.

## Rerun after the AR multiline event fix

The rerun used AR host `53074b5`, including `b5cec4e` for multiline
assistant events, with the previously approved ARM64 guest and agent manifest
from activation `10`. The practice run completed and saved a signed
checkpoint, while the prerequisite TG read timed out before reaching GitHub.
AG returned the read authorization in 56.8 ms. A subsequent write-only Run
`01a2c1aa-d11d-7646-94c7-ece60bd47fe2` also completed and saved a signed
checkpoint. AG authorized the exact canary as decision
`01a2c1ac-2457-7d64-a1a1-1d4a27847438`. TG reconciled the ambiguous result to a
trailing newline in the projected relay credential. Go rejected the request
header before transmission, the relay had no reservation, and GitHub returned
zero exact matching comments. Each attempt retained its own Run and invocation
identity. The next attempt used a fresh Session after correcting the credential.

A lost LLMGW key-mint response and a subsequent Codex-declared failure both
ended before TG received a write. AR reconciled and revoked the unused model
key. Independent GitHub queries and the relay reservation check showed no
canary from those attempts.

The successful write used Session `01a2c1b6-7752-789d-a909-36b2f57dcaf9`,
Execution `01a2c1b8-0797-76fa-8e80-489632324aaa`, and AG Run
`01a2c1b7-7709-7428-9a2f-8462246bd841`. AG admitted the Run under version `15`
and activated exact write policy version `16`, digest
`sha256:e08a6f2a915ab7f3e308420462990a5195e38bac991b5d385ef282c16f82cd9c`.
It constrained the comment to the Run, scratch PR and exact normalized
arguments. TG invocation `01a2c1b8-bc7e-7ec5-98d3-7ea4f35b7a32` matched AG
allow `01a2c1b8-cbee-7f6d-bd47-4128ebe0a2b0` and its outbox row. GitHub
returned 201, request `C4A6:17D1:1D76746A:2CF83726:6B33A40B`, and an
independent query found exactly one matching
[continuation canary](https://github.com/bdobrica/thinkpixel-tg-demo-scratch-20261229/pull/1#issuecomment-8185104789).
Codex reported `post_tool` and the marker `MAPLE-BRIDGE-4830`. Both AR and AG
recorded success, with AG completing the Run at `12:14:12.907435Z`.

AR saved signed checkpoint `01a2c1b8-f1b5-7877-83e3-3cdaa6e84e39`, manifest
digest `sha256:7b5d5ca7541cc610c639ae92ee08601ac85047f199ccc37a3a1f52050ab113cd`,
including the workspace and Codex thread `01a2c1b8-943c-7da0-833d-7423f0015bb8`.
The original sandbox `01a2c1b8-0b2c-7867-ab65-88d27a941798` was released.
An independent Kubernetes query verified the original Kata Pod
`e4823fed-78a6-4d8f-968f-960fd8729beb` was absent before the next admission.
AG removed the comment authorization by activating signed read-only version
`17`, digest `sha256:371652752c91cc39957e5a4f385ba56913adffc378b55723cd0466684ccab351`.
TG switched the relay to read-only and verified the scratch PR read path.

AR restored the checkpoint under deny-all networking, verified the workspace
file and exact prior Codex thread, and retired the offline probe. The same
Session returned to `IDLE` at version `7`. AG then admitted distinct Run
`01a2c1bb-a898-7c26-aba6-5393dc94e207` at policy version `17` with the same
immutable agent version.

AR lost the execution key-mint response for this first continuation
admission before creating a sandbox. The worker claimed the Run and never
started it. The caller cancelled it at `12:19:01.154552Z`. AR found the
unused LLMGW key and confirmed its revocation. The Session retained the
signed checkpoint and entered `DEGRADED` at generation `2`. AR's existing
resume operation requires `SUSPENDED`. Re-admission as generation `3`
would require a new verified handoff, which the current recovery path
does not provide. The earlier comment was preserved and never replayed.

AG restored the original five-minute PostgreSQL checkpoint interval and
verified synchronous commits, `fsync`, and full-page writes. Read-only
activation `17` remained active after both Runs were terminal.

## Closure rerun after the key-mint timeout fix

AR host `717ccbb` separated the LLMGW key-mint response deadline from the
other admin requests. Its test accepted an 11-second acknowledgement with one
request and still honored a shorter caller deadline. A live scoped key was
minted and revoked, then received HTTP 401. AG kept the approved guest and
five-minute Run deadline. The operator completed another PostgreSQL checkpoint
before the timed pair with synchronous commits, `fsync`, and full-page writes
enabled.

The operator authorized a distinct closure canary. The first claim committed
but AR lost the response before creating an Execution. AG cancelled that
expired Run. AR verified the Session remained `READY` with no Executions, and
TG verified zero closure comments and an unclaimed relay reservation. A
separate worker-only probe completed through claim, start, four renewals and
completion. Each worker response was under 134 ms.

AG admitted write Run `01a2c1c7-c1e4-7034-944b-410b989b4a84` under policy
version `18` for AR's ready Session. AG activated exact-write version
`19`, digest `sha256:b6d9708e3c17e1e1313faa237e4be7f9b769fce3c326ba4581b3c0bb6983f7d4`.
TG invocation `01a2c1c9-10bb-7e0a-8469-7e0be3b089e1` matched AG allow
`01a2c1c9-203e-7e0a-b846-69f9cfe0b739` and the durable outbox. GitHub returned
201, request `C4CA:17AE:17E4109E:2482B653:6B33A83D`. An independent query
confirmed one exact [closure comment](https://github.com/bdobrica/thinkpixel-tg-demo-scratch-20261229/pull/1#issuecomment-8185565297).
AG recorded `COMPLETED` at `12:32:10.526582Z` and activated signed read-only
version `20`, digest
`sha256:894504e920c6a999d64ab856313288542e44b6312d94db2101c41d0cdeca65d1`.

AR completed Execution `01a2c1c8-5bdf-75d7-b415-d9c4b6c6c894` in Session
`01a2c1c2-4b95-7e23-8c00-f361f27fb189`. Codex reported `post_tool` and the
marker `MAPLE-BRIDGE-4832` in a multiline response. AR saved signed
checkpoint `01a2c1c9-6328-783b-979f-7dbbca927a7b` for Codex thread
`01a2c1c8-f13b-7500-a244-1bda2d6dada0`. AR released sandbox
`01a2c1c8-5feb-70ef-8342-7a1c4830f1d1`. An independent Kubernetes query
confirmed that original Kata Pod `e864618f-d0ef-4f8a-a8f2-0725bdaabb4d` was
absent before the next admission.

The normal offline restore verified the signed workspace and thread, removed
the restore probe, and returned the same Session to `IDLE` version `7`. TG
disarmed the one-write relay and verified the read path. AG then admitted Run
`01a2c1cb-b53b-756b-8653-31955bcc3c06` under signed read-only version `20`.

AR started Execution `01a2c1cc-2ac8-7cf5-8554-01a35c808e29` as generation
`2` of the same Session. It used the restored Codex thread on replacement
Kata Pod `eabcec2d-fd8f-4d68-9035-eda67802933f`, with sandbox
`01a2c1cc-2d66-7b75-99b8-a475c8437b1f`. An independent live file check
matched the checkpoint workspace SHA-256
`28830b24aa7d212fa2ba0aabd77ff693f1cdd654df7af3be39bc8145902b4d79`.
Codex recalled the prior successful comment and the unsupplied marker
`MAPLE-BRIDGE-4832` in a multiline response. B recorded three live LLMGW
responses, 28,575 input tokens and 250 output tokens. AR reported
`SUCCEEDED`. AG recorded `run.completed` event
`01a2c1cd-108f-72bc-995e-33cfb55cd546` at `12:36:11.535950Z`.

The optional GET during B returned a transport error. TG acquired invocation
`01a2c1cc-d528-7bef-b771-403c94308276` and AG had no decision for that
invocation. The earlier v10 run records a successful native GET.

Both closure sandboxes were released and Kubernetes confirmed both exact Pod
UIDs absent. AR revoked both execution-scoped LLMGW keys. With no active AG
Runs, the operator restored PostgreSQL's five-minute default checkpoint
interval and checked that `fsync`, `full_page_writes`, and
`synchronous_commit` were enabled. AG, OPA, identity, TG, and both
PostgreSQL StatefulSets were Ready.

Use the [AG deployment instructions](../../../deploy/README.md) to install
the services. The companion repositories document the AR launcher and TG
setup in `ThinkPixelAR/cmd/thinkpixelar/README.md#governed-demo` and
`ThinkPixelTG/docs/homelab-deployment-evidence.md`. Follow the
[governed HTTP contract](../../contracts/governed-runtime-http.md) to admit
the first Run after AR and TG are ready. Activate a rule scoped to its exact
Run and authorized comment body, and pass the Run ID to AR. After signed
checkpoint validation and deletion of the first sandbox, restore the Session
offline, activate read-only policy, and admit a second Run for that Session
using the same approved agent version.

### Supplemental GitHub read

A fresh read-only v20 Run `01a2c1d0-7ba7-7b93-9fe1-3f5b57a1bcc4` tested
the compiled `github.pull.get@1.0.0` from native Codex on Kata. TG
invocation `01a2c1d1-d263-7e19-9b38-c42fe9f5fbf9` matched AG allow
`01a2c1d1-e476-76cc-a67f-6967bf639015` and the durable outbox. The AG
authorization response was HTTP 200 in 68 ms. GitHub returned HTTP 200
for PR object `6115648769`, request
`C4D8:17AE:1800AEF1:24AE668F:6B33AA7B`. Codex saw a transport error
after roughly nine seconds. AG and AR completed the Run, AR revoked the model
key, and the sandbox and Pod were removed.

A separate operator probe used the Streamable HTTP endpoint directly under
read-only Run `01a2c1d3-6f6c-72e3-ae17-11f15c327cb9`. It returned
`service_unavailable` within the existing server deadline and made no
provider request. AG recorded allow
`01a2c1d4-11ea-7131-b079-39d6af05c4f8` for TG invocation
`01a2c1d4-0281-7330-826b-3a58eae5df7f`. The client-facing AG HTTP request
ended with 503 after 4.984 seconds. The operator cancelled the disposable
Run through the AG caller API after its worker lease expired.

TG removed the temporary relay, scoped credential and per-Run resources.
An independent GitHub query after cleanup confirmed one closure canary
(`8185565297`) and one earlier continuation canary (`8185104789`). AG
retained signed read-only activation `20`.

## Standard AG candidate with deployment-configured deadlines

The supplemental read exposed two latency boundaries. One AG request committed
an allow and returned 503 at 4.984 seconds. A separate native invocation received
GitHub 200 upstream and hit the bridge's nine-second response-header wait.
PostgreSQL diagnostics observed AG checkpoint file synchronization taking
up to 3.921 seconds and TG checkpoint file synchronization taking up to
7.744 seconds. A cold copy was staged on separate storage during diagnosis.
The operator retained the original PostgreSQL PVC and exported the unused
copy offline after the decision to tune timeouts.

AG published and deployed source `2cd766f011b06066df761a01d1f3e52b31ae460a`.
This candidate removes the legacy demo installer and direct fixture database
seeding. The standard AG image loads an optional deployment JSON file with
environment and flag overrides. Both platform manifests have attached
BuildKit SBOM and provenance.

| Published artifact | Immutable digest |
|---|---|
| `quay.io/bdobrica/thinkpixelag:one-path-2cd766f011b0` | `sha256:f3b4d0f7b510c2090c6cdff23392b7d955305c3fb7cb48b158da84967da069d2` |
| Linux AMD64 manifest | `sha256:ac07954e95c3791f20d7538fbde0b09d9e878ecd37beec5c39bc7675d477d43e` |
| Linux ARM64 manifest | `sha256:c690000dc2cbbabd02194c20587c14b5d707b59dcbed0ed6613c5f75ccfee45c` |

The homelab mounts `/config/deployment.json` through the existing configuration
volume. Its read decision ceiling is 25 seconds, HTTP handler deadline
22 seconds, PostgreSQL statement deadline 18 seconds and lock timeout
8 seconds. Trusted read decisions still expire at the earliest applicable
configured ceiling, requested deadline, worker lease or Run deadline.
Write decisions retain their five-second ceiling. PostgreSQL uses its
original claim with synchronous commits, `fsync`, full-page writes and
the default five-minute checkpoint interval.

The exact published AMD64 image passed the normal-container startup smoke
with a file-only OIDC configuration and an environment listener override.
Trivy reported zero high or critical findings on both platform manifests.
On the homelab, AG rolled out one Ready replica. Its normal HTTP interface
returned 200 from `/readyz`, 401 for a protected agent read with no token,
and 200 for the same read with the registered caller. The operator's signed
policy read confirmed stable activation `20` at this check.

`make verify` passed against isolated PostgreSQL and OPA, including contract
and OpenAPI checks, unit and race tests, Rego tests, PostgreSQL integration and
end-to-end tests, dependency checks and the restricted container smoke.

The deployed candidate's trusted mTLS endpoint received the normal
`github.pull.get@1.0.0` tuple for the already completed continuation Run
`01a2c1cb-b53b-756b-8653-31955bcc3c06`. It returned HTTP 200 in 116 ms with
`deny`, reason `run_inactive`, an empty grant, and a 25-second decision
timestamp interval. The interval confirms the mounted setting was used.
The deny committed as audit and outbox decision
`01a2c204-c498-7151-90b1-73aa4c4971f8`. This check made no provider request.

### Standard AR and TG read verification

The approved standard AR guest
`docker.io/library/thinkpixel-codex@sha256:f7a911c65ea3f17b4998ba5d9d5255e62a7c7356b799428da6ed2873ec5e2c02`
resolved to AG manifest
`sha256:8c76256620ff7d31fac8c50c34b701b29ecb693d6612ff36b54c347249c2f713`.
The manifest declares `gpt-6-luna`, `github.pull.get`, a 300-second
Run limit and two tool calls. The operator approved it as
`01a2c20d-be5c-7255-b331-30ead8e293a1`.
Signed policy artifact revision 22 became stable activation 21 with digest
`sha256:653fe9f563ac67c0483837033bb0f5f5a764c7e5a39da1e1f3250293e385ace7`.
The rule binds the new approved manifest, caller, worker, TG identity, tool
version `1.0.1`, exact scratch pull request projection and the tool's
25-second requested deadline. Comments remain denied.

The first attempt's AR port-forward still pointed at the AG Pod replaced
during rollout. A fresh mTLS forward reached the worker route, and AR
subsequently claimed Run `01a2c20f-ce73-72ec-b40f-33fd29f55c1a` with fence
one. The per-Run TG gateway Pod encountered a PostgreSQL connection refusal
before AR started a sandbox or minted a model key. The Run expired before
START with zero tool decisions. AG then confirmed `CANCELLED` version two
through its caller API using a 25-second caller timeout. TG verified the same
image started after a standard Kubernetes restart and used the restart policy
for the next check.

The fresh Run `01a2c217-b5fd-74d9-9ee3-2c675665259c` entered RUNNING under
stable activation 21. It used the standard TG image
`quay.io/bdobrica/thinkpixeltg@sha256:25a47b079ea84982f225b76f4bf3fe4cba39b840d0437687836aeff36c836560`.
The reviewed `github.pull.get@1.0.1` catalog entry supplied the 25-second
requested deadline. TG obtained its scoped connector access through the
projected-credential relay. The reported MCP dispatch budget was 40 seconds.

| Result | Evidence |
|---|---|
| AR Session | `01a2c214-7511-70f1-8e25-a2468a1b5db1` |
| AR Execution | `01a2c218-2b64-7743-8cb7-613f5b1eb86f` |
| Kata Pod | `37c94469-c000-47fe-a9b8-4f667086b9e0` |
| TG invocation | `01a2c219-1724-7348-a8d7-9a045f84ba52` |
| AG allow, audit and outbox | `01a2c219-26b2-738f-b122-ed8000c38638` |
| Sole GitHub GET | HTTP 200, request `C4C5:1803:1B017F87:293F3BA0:6B33BCC8`, PR object `6115648769` |
| AG completion | `01a2c219-b1c2-7744-9ed3-9954b15a76b5` at `13:59:53.538926Z` |

AG returned the allow in 8.539 seconds, exceeding the earlier five-second
authorization budget. TG returned its MCP success response 22.522 seconds after
invocation creation. The caller received Codex's `post_tool` result and
`execution.completed` with `CODEX_COMPLETED` and `SUCCEEDED`. AR recorded
35,226 input tokens and 1,099 output tokens from the live LLMGW path.
AG confirmed both verification Runs were terminal and no active Runs
remained. AR verified its sandbox was released, the exact Sandbox and Pod
were absent, and the execution-scoped LLMGW key was disabled.

TG recorded one provider GET and zero writes for this Run. It retired the
per-Run gateway resources, relay and tunnel. Both standing deployments and
PostgreSQL StatefulSets remained Ready. The scoped TG candidate qualified the
read flow. The standing TG Deployment continued to use
`sha256:7c326d77c36e5ce79b5b9d261362338ef5c937673895383e7a46e49fb6cb139b`
while TG tracks the candidate's inherited Go toolchain and dependency
advisories flagged by its aggregate security gate.

### Standard release write and resume pair

The full suite rerun used the normal AG, AR and TG release entry points and
the same pinned ARM64 guest as the standard read verification. AG approved
manifest
`sha256:918ce9f4d571fcc90ccd1fca84751d1cf3d228ad5b95630e55fe1506cd29ccc3`
as `01a2c22c-3a89-727e-b58d-51a259a0bd5e`. The manifest declares both
reviewed GitHub tool IDs, `gpt-6-luna`, a 300-second Run deadline and two
tool calls. The homelab used the existing database volume and durability
settings. The operator ran an ordinary checkpoint before A and waited out
the default timed checkpoint before B.

Signed stable epoch `22` admitted write Run
`01a2c230-b370-7083-aee2-1f93a94707a0`. Signed epoch `23`, digest
`sha256:8b4d29590c08aa24e5eaaff80d24448c2d8b7bd2f20083618b3e03659aaa6aba`,
allowed `github.pull.comment@1.0.1` for that exact Run, caller, AR worker,
TG principal, scratch PR and body digest. The reviewed tool requested a
25-second deadline. AG retained its five-second write decision ceiling.

TG invocation `01a2c232-02c9-774d-8a11-17e646282514` matched AG allow
`01a2c232-2518-7098-931b-e6c7ea812f29` and its durable outbox event.
GitHub returned HTTP 201, request `C4AA:132FBA:1FEC1066:30B30202:6B33C31C`.
An independent GitHub query found exactly one matching
[suite canary](https://github.com/bdobrica/thinkpixel-tg-demo-scratch-20261229/pull/1#issuecomment-8188709025).
AG recorded `run.completed` event `01a2c232-4cf4-7724-9952-6688e0f25beb`
at `14:26:46.132565Z`. The operator activated signed read-only epoch
`24`, digest
`sha256:7777764d0f78db05c8db6264c8dc69ee099a37e708f62fd5c4781eafd109bbff`.

AR Execution `01a2c231-390b-71cb-88fe-8b48a5e12858` completed
successfully in Session `01a2c22e-9dc7-7731-b3b6-5d65152aea94` on Kata
Pod `b24f37de-1c12-4dcc-8a02-f5f5b984a8d3`. Codex returned `post_tool`
for the comment and marker `CEDAR-FERRY-6149` on thread
`01a2c231-dda5-7243-980d-c2f2a0ae46b2`. AR saved signed checkpoint
`01a2c232-4d02-7572-b809-7fec318b7df9`, released the sandbox and revoked
the first execution key. Independent Kubernetes checks confirmed the
original Pod was gone. The normal offline restore verified the checkpoint
and returned the same Session to `IDLE` version `7`.

AG admitted read-only Run `01a2c236-132b-772d-9585-f667eb22f1a3` on
the same manifest and signed epoch `24`. AR Execution
`01a2c236-6fd7-72ed-a2c7-ab53c5e4658c` used replacement Kata Pod
`c2858c62-66f6-40f9-9829-676775f3ed5f` and the original Codex thread.
A live workspace check matched the checkpoint file SHA-256
`28830b24aa7d212fa2ba0aabd77ff693f1cdd654df7af3be39bc8145902b4d79`.
Codex recalled the prior marker and successful comment. It returned
`post_tool` with `isError=false` for `github.pull.get@1.0.1`, then
completed with `CODEX_COMPLETED` and `SUCCEEDED`. The output omitted the
optional repository finding.

TG invocation `01a2c237-6e18-7552-871b-081c0a7ebd5d` matched AG allow
`01a2c237-83d5-7e70-8ad1-7bac624f01a8` and its durable outbox event.
GitHub returned HTTP 200, request `C4D4:1ECFC:1FA461E7:3062BEE2:6B33C480`,
for PR object `6115648769`. AG recorded `run.completed` event
`01a2c238-3adf-757c-a6c5-9396dfb30b85` at `14:33:14.719078Z`.

Both Kata Pods and the offline probe were gone, both scoped LLMGW keys
were disabled, and the per-Run watchers cleaned up successfully. AG, OPA,
identity, TG and both PostgreSQL StatefulSets were Ready. AG remained on
read-only epoch `24` with zero active Runs, the original PostgreSQL volume
and five-minute checkpoint interval, and `fsync`, `full_page_writes`
and `synchronous_commit` enabled. The scoped run gateways used the
standard TG image `sha256:25a47b079ea84982f225b76f4bf3fe4cba39b840d0437687836aeff36c836560`
(companion TG evidence commit `2c72801` in `ThinkPixelTG`).
The standing TG Deployment continued to use `sha256:7c326d77c36e5ce79b5b9d261362338ef5c937673895383e7a46e49fb6cb139b`.
