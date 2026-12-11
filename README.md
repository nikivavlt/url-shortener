# URL Shortener

A URL shortener built as Go microservices: users register, create short links, follow them and see click analytics. Services talk over gRPC behind a REST gateway. Clicks flow through Kafka into ClickHouse. Metrics, traces and logs are collected with Prometheus, Jaeger and Loki, and shown in Grafana.

## Architecture

```mermaid
flowchart LR
    client([Client]) -- REST :8080 --> gateway

    subgraph services[Services]
        gateway[gateway]
        user[user]
        url[url]
        analytics[analytics]
    end

    gateway -- gRPC --> user
    gateway -- gRPC --> url
    gateway -- gRPC --> analytics
    url -- gRPC: link limit --> user
    analytics -- gRPC: link owner --> url

    user --> postgres[(PostgreSQL)]
    user --> redis[(Redis)]
    url --> mongo[(MongoDB)]
    url --> redis
    url -- click events --> kafka[[Kafka]]
    kafka --> analytics
    analytics --> clickhouse[(ClickHouse)]
```

A redirect, end to end: the gateway receives `GET /{code}` and calls `url.Redirect`. url looks the link up in Redis (falling back to MongoDB), answers with the original URL, and publishes a click event to Kafka. analytics consumes the event and stores it in ClickHouse in batches. The gateway replies `302` with the original URL in `Location`.

Observability, running alongside:

| Signal   | How it is collected                                                                                       | Where to look                                                            |
| -------- | --------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------ |
| Metrics  | Prometheus scrapes `/metrics` on each service                                                             | Grafana dashboard "URL shortener observability"                          |
| Traces   | Each service sends spans over OTLP to Jaeger; trace context is passed between services in request headers | Jaeger UI, or Grafana → Explore → Jaeger                                 |
| Logs     | Services write JSON logs with `trace_id` to stdout; Promtail ships container logs to Loki                 | Grafana → Explore → Loki; the "View trace" link opens the matching trace |
| Profiles | `net/http/pprof` on each service's metrics port                                                           | `go tool pprof` (see [Profiling](#profiling))                            |

## Services

| Service       | Port           | Responsibility                                                                                                                              | Storage                                                                 |
| ------------- | -------------- | ------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------- |
| **gateway**   | `8080` (REST)  | Public HTTP API. Checks the access token for protected routes and forwards requests to the other services over gRPC.                        | none                                                                    |
| **user**      | `50051` (gRPC) | Registration, login, logout, token refresh and session checks (JWT). Owns each user's link limit.                                           | PostgreSQL (users, subscriptions), Redis (sessions)                     |
| **url**       | `50052` (gRPC) | Creates, lists and deletes short links, and resolves redirects. Enforces the user's link quota. Publishes a click event for every redirect. | MongoDB (links, quotas), Redis (link and limit cache), Kafka (producer) |
| **analytics** | `50053` (gRPC) | Consumes click events and answers analytics queries: total clicks, clicks per day, top referers. Only the link's owner may see them.        | Kafka (consumer), ClickHouse                                            |

Each service also serves Prometheus metrics and pprof on an internal metrics port (gateway `9101`, user `9102`, url `9103`, analytics `9104`).

## Contracts

- **gRPC** (between services): [`shared/proto`](shared/proto)
  - [`user/v1/user.proto`](shared/proto/user/v1/user.proto): Register, Login, Logout, ValidateSession, RefreshToken, GetLimit
  - [`url/v1/url.proto`](shared/proto/url/v1/url.proto): CreateShortURL, GetURL, DeleteURL, ListUserURLs, Redirect
  - [`analytics/v1/analytics.proto`](shared/proto/analytics/v1/analytics.proto): GetAnalytics

  Generated Go code is committed in [`shared/pkg/proto`](shared/pkg/proto), so building does not need `buf`. After changing a `.proto` file, run `make proto-gen`.

- **REST** (gateway, `http://localhost:8080`). Errors are returned as `{"error": "message"}`.

  | Method   | Path                       | Auth   | Body / query                                                         | Success                                                   |
  | -------- | -------------------------- | ------ | -------------------------------------------------------------------- | --------------------------------------------------------- |
  | `POST`   | `/api/v1/auth/register`    |        | `{"email", "password"}` (password ≥ 8 characters)                    | `201` `{"user_id"}`                                       |
  | `POST`   | `/api/v1/auth/login`       |        | `{"email", "password"}`                                              | `200` `{"access_token", "refresh_token"}`                 |
  | `POST`   | `/api/v1/auth/refresh`     |        | `{"refresh_token"}`                                                  | `200` `{"access_token", "refresh_token"}`                 |
  | `POST`   | `/api/v1/auth/logout`      | Bearer |                                                                      | `200`                                                     |
  | `POST`   | `/api/v1/urls`             | Bearer | `{"original_url", "expires_in"}` (`expires_in` in seconds, optional) | `201` `{"short_code", "short_url"}`                       |
  | `GET`    | `/api/v1/urls`             | Bearer | `?limit=` (max 100) `&cursor=`                                       | `200` `{"urls": [...], "next_cursor"}`                    |
  | `DELETE` | `/api/v1/urls/{code}`      | Bearer |                                                                      | `204`                                                     |
  | `GET`    | `/api/v1/analytics/{code}` | Bearer | `?days=` (default 30, max 365)                                       | `200` `{"total_clicks", "clicks_by_day", "top_referers"}` |
  | `GET`    | `/{code}`                  |        |                                                                      | `302` with `Location: <original URL>`                     |

  "Bearer" means the header `Authorization: Bearer <access_token>`.

## Quick start

Requirements: Docker with Docker Compose v2.24 or newer. The commands below also use `curl` and [`jq`](https://jqlang.org/).

### 1. Start everything

```bash
git clone <repository-url> url-shortener
cd url-shortener
docker compose up -d --build
```

The first run builds four images and pulls the infrastructure images, which takes a few minutes. When it finishes, 14 containers are running:

```bash
docker compose ps
```

The services may restart a few times while Kafka, MongoDB and ClickHouse start up; that is expected. Wait until `docker compose ps` shows `user`, `url`, `analytics` and `gateway` as `running` for a few seconds in a row.

### 2. First requests: the full cycle

```bash
# Register and log in
curl -s -X POST localhost:8080/api/v1/auth/register \
  -d '{"email":"alice@example.com","password":"password123"}'
# {"user_id":"..."}

TOKEN=$(curl -s -X POST localhost:8080/api/v1/auth/login \
  -d '{"email":"alice@example.com","password":"password123"}' | jq -r .access_token)

# Create a short link
CODE=$(curl -s -X POST localhost:8080/api/v1/urls \
  -H "Authorization: Bearer $TOKEN" \
  -d '{"original_url":"https://go.dev"}' | jq -r .short_code)
echo "$CODE"

# Follow it: 302 to the original URL
curl -i localhost:8080/$CODE
# HTTP/1.1 302 Found
# Location: https://go.dev

# List your links
curl -s localhost:8080/api/v1/urls -H "Authorization: Bearer $TOKEN" | jq

# Click analytics. Clicks are written in batches every few seconds, so wait briefly first.
sleep 6
curl -s localhost:8080/api/v1/analytics/$CODE -H "Authorization: Bearer $TOKEN" | jq
# {"total_clicks": 1, "clicks_by_day": [...], "top_referers": [...]}
```

Without `jq`, run the login and create requests on their own and copy `access_token` and `short_code` from the output.

If a request returns `503` or `502` right after startup, a service is still starting; wait a few seconds and retry.

### 3. Look inside

| Tool       | URL                    | Notes                                                                                                                                           |
| ---------- | ---------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| Grafana    | http://localhost:3000  | Login `admin` / `admin`. Dashboard: Dashboards → "URL shortener observability". Logs: Explore → Loki, e.g. `{container="/url-shortener-url-1"}` |
| Jaeger     | http://localhost:16686 | Pick service `gateway` and click "Find Traces" to see a request across all services                                                             |
| Prometheus | http://localhost:9090  | Raw metrics and scrape targets                                                                                                                  |

### 4. Stop

```bash
docker compose down      # stop, keep data
docker compose down -v   # stop and delete all data
```

## Development

### Repository layout

```
gateway/  user/  url/  analytics/   one Go module per service: cmd/ (entry point), internal/, Dockerfile
shared/                             .proto contracts and generated Go code
integration/                        end-to-end tests (Testcontainers)
load/                               k6 load test
boilerplates/                       Prometheus, Grafana and Promtail configuration
go.work                             Go workspace tying the modules together
```

### Lint and test

```bash
# Every module, the same as CI
for m in user url gateway analytics; do (cd $m && golangci-lint run ./... && go test -race ./...); done

# End-to-end tests (Docker required)
make test-int
```

CI ([`.github/workflows/ci.yml`](.github/workflows/ci.yml)) runs lint, tests and a Docker build for every service on pull requests to `main`.

### Running a service outside Docker

Each service can run directly with `go run` (`make run-user`, `make run-url`, `make run-analytics`, `make run-gateway`) while the infrastructure runs in Docker. Stop that service's container first, since they use the same ports.

Run from the repository root. Each service reads `<service>/.env` (not committed): use the variables from that service's `environment:` block in [`docker-compose.yml`](docker-compose.yml), with container names replaced by `localhost`. For example: `REDIS_HOST=localhost`, `USER_SERVICE_ADDR=localhost:50051`, `KAFKA_BROKERS=localhost:9092` (Kafka's port for the host, not `29092`), `OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317`, and for user `DATABASE_URL=postgres://postgres:postgres@localhost:5433/url_shortener?sslmode=disable`.

### Load test

[`load/script.js`](load/script.js) runs 100 virtual users for 30 seconds; each registers, logs in, creates 10 links and follows each one.

Grafana dashboard:
<img width="1214" height="747" alt="Screenshot 2026-12-05 at 15 03 45" src="https://github.com/user-attachments/assets/d1a9057f-cbdd-42d2-8615-0461cf9185bc" />

```bash
k6 run load/script.js

# or without installing k6
docker run --rm --network url-shortener_default -e BASE_URL=http://gateway:8080 \
  -v "$PWD/load:/load:ro" grafana/k6 run /load/script.js
```

At the end it prints RPS, p50/p95/p99 latency and error rate, plus a link to the Grafana dashboard zoomed to the test window, where the same numbers appear in the "HTTP requests per second", "HTTP latency" and "HTTP error rate" panels. Each run adds about 2,500 users and 25,000 links to the local databases.

### Profiling

pprof is served on each service's metrics port, which is only reachable inside the Docker network. To profile a service from your machine, publish its metrics port in `docker-compose.yml` (e.g. `"9103:9103"` for url), then:

```bash
go tool pprof http://localhost:9103/debug/pprof/profile?seconds=30   # CPU
go tool pprof http://localhost:9103/debug/pprof/heap                 # memory
```
