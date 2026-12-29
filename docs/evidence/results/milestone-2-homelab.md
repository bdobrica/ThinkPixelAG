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
