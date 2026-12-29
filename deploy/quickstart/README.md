# Quickstart with the `0.1.0-rc.3` OCI image

These manifests run the published multi-architecture image
`quay.io/bdobrica/thinkpixelag:0.1.0-rc.3` (`linux/amd64`, `linux/arm64`) with
its minimum required dependencies: pinned PostgreSQL 18.4, pinned OPA 1.19.0,
and the forward-only schema migration Job (`/thinkpixelag-migrate`).

Both examples use the standard application image and configuration path
(`THINKPIXELAG_CONFIG_FILE` + `THINKPIXELAG_*` environment variables). Credentials
and OIDC URLs are local evaluation placeholders; replace them before exposing
the service beyond localhost.

## Docker Compose

```sh
docker compose -f deploy/quickstart/compose.yaml up --detach --wait
curl -i http://127.0.0.1:8080/livez
curl -i http://127.0.0.1:8080/readyz
```

Override ports if `5432`, `8181`, or `8080` are already in use:

```sh
POSTGRES_PORT=15432 OPA_PORT=18181 AG_PORT=18080 \
  docker compose -f deploy/quickstart/compose.yaml up --detach --wait
```

`/livez` returns `200 OK`. `/readyz` fails closed with `503` until an active
policy is bootstrapped into PostgreSQL (see [operator bootstrap](../../docs/operations/bootstrap.md)
or the [full local sandbox](../../docs/examples/local-sandbox/README.md) with a
local OIDC issuer).

Clean up:

```sh
docker compose -f deploy/quickstart/compose.yaml down --volumes
```

## Minimal Kubernetes manifest

```sh
kubectl apply -f deploy/quickstart/kubernetes.yaml
kubectl -n thinkpixelag-quickstart wait --for=condition=complete job/thinkpixelag-migrate --timeout=120s
kubectl -n thinkpixelag-quickstart get pods,svc
kubectl -n thinkpixelag-quickstart port-forward svc/thinkpixelag 8080:8080
```

In a second terminal:

```sh
curl -i http://127.0.0.1:8080/livez
curl -i http://127.0.0.1:8080/readyz
```

Edit `ConfigMap/thinkpixelag-quickstart-config` (`deployment.json`) and
`Secret/thinkpixelag-quickstart-secrets` to point at your real OIDC issuer and
audience. To enable governed Run/agent routes, supply a 32+ byte
`THINKPIXELAG_CURSOR_HMAC_KEY` in the Secret and add either `runtime_file` or
inline `runtime_policy_channel` and `runtime_authority_constraints` in
`deployment.json` (or `THINKPIXELAG_RUNTIME_*` environment variables). See the
[configuration reference](../../docs/configuration.md) for all settings and the
[production base manifests](../kubernetes/base/kustomization.yaml) for hardened
cluster deployments.

Clean up:

```sh
kubectl delete -f deploy/quickstart/kubernetes.yaml
```
