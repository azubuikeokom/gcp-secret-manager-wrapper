# gcp-secret-manager-wrapper (smw)

A small Go service that reads secrets from **GCP Secret Manager**, parses each one by the
format declared in config (`json`, `yaml`, `env`, `raw`), unmarshals the result into typed
structs, and serves a searchable page where engineers can find a key and reveal or copy its value.

Secret values are never written into the HTML. The page shows keys only; each Reveal or Copy
fetches one value from `POST /api/reveal`, which is audit-logged (key name, never the value).

## Quick start

```sh
make deps                      # go mod tidy: downloads the GCP SDK and yaml, writes go.sum
cp configs/config.example.yaml configs/config.yaml
make dev                       # fake data, no GCP needed -> http://127.0.0.1:8080
make test
```

Against real Secret Manager (uses Application Default Credentials):

```sh
gcloud auth application-default login
# edit configs/config.yaml with your projects and secrets
make run
```

The identity needs `roles/secretmanager.secretAccessor` on the configured secrets
(and `roles/secretmanager.viewer` on the project for label discovery and metadata).

## Configuration

```yaml
server:
  port: 8080          # default 8080
  cache_ttl: 5m       # default 5m; the Refresh button bypasses it
  fetch_timeout: 10s  # per Secret Manager call
  concurrency: 8      # parallel fetches

sources:
  - project: acme-prod
    secrets:
      - name: payments-api-env   # secret ID
        group: Payments          # page section, default "Ungrouped"
        format: json             # json | yaml | env | raw
        version: latest          # default latest, or a pinned number
        include: [DB_HOST]       # or exclude: [...] (not both)
        rename: { DB_HOST: Database host }
  - project: acme-staging
    discover:                    # load every secret with these labels
      labels: { team: payments } # empty ({}) or omitted = every secret in the project
      format: json
      group: Payments (staging)
```

With `discover`, secrets you also list under `secrets` keep their own settings and
are not loaded twice.

Nested JSON/YAML is flattened to dot paths (`db.primary.password`, `list.0`).
Unknown fields and invalid formats stop startup with every error listed.

Flags / env:

| Flag | Env | Default |
| --- | --- | --- |
| `-config` | `SMW_CONFIG` | `configs/config.yaml` |
| `-fake` | `SMW_FAKE` | off; path to a fake secrets YAML |
| `-addr` | `SMW_ADDR` | `127.0.0.1:<port>`, or `:<port>` with IAP |
| `-iap-audience` | `SMW_IAP_AUDIENCE` | off |

## Security model

- **Auth:** set `-iap-audience` when deployed behind Identity-Aware Proxy; every request
  except health checks must carry a valid IAP JWT. Without it the server runs in local dev
  mode and binds to `127.0.0.1` only.
- **No values in HTML, logs, or caches:** values live in process memory; responses send
  `Cache-Control: no-store` and a strict CSP (no inline script).
- **CSRF:** `/api/reveal` requires a custom header and JSON body; `/refresh` checks origin.
- **Parse errors** report position only, never payload bytes.

## Layout

```
cmd/smw            entry point, flags, graceful shutdown
internal/config    YAML config: load, defaults, validation
internal/source    SecretSource interface; GCP and Fake implementations
internal/parse     json / yaml / env / raw -> []model.Entry, filters, renames
internal/model     Secret, Entry, Group, PageData structs
internal/loader    concurrent fetch -> parse pipeline, retries, per-secret errors
internal/render    html/template + embedded CSS/JS
internal/server    routes, IAP auth, cache, audit log, security headers
```

## Endpoints

| Route | Purpose |
| --- | --- |
| `GET /` | the page |
| `POST /api/reveal` | one value, audited |
| `POST /refresh` | reload from Secret Manager |
| `GET /healthz` | liveness |
| `GET /readyz` | ready after the first load |

## Status vs. PRD

Done: milestones 1 and 2 (config, SDK client, all four parsers, structs, template, search,
mask/reveal/copy, grouping, per-secret errors, cache, health checks), plus IAP auth,
audit logging, security headers, label discovery, and nested key paths.

Next (milestone 3): per-user IAM filtering (`TODO` in `internal/server/server.go`),
deployment config for Cloud Run + IAP, security review.

Note: `configs/config.yaml` is git-ignored. For Cloud Run, mount the config from a
Secret Manager secret or ConfigMap rather than baking it into the image.
