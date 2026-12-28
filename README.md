# notification-engine-personalized

[![CI](https://github.com/dinailman/notification-engine-personalized/actions/workflows/ci.yml/badge.svg)](https://github.com/dinailman/notification-engine-personalized/actions/workflows/ci.yml)

A Go service that sends each user the right reminder at the right local time, once. It stores users, channel preferences and rules, turns scheduled rules and incoming events into notifications, holds them during the user's quiet hours, and delivers them through a worker with retries and a log of every attempt.

The full design is in [docs/TRD.md](docs/TRD.md).

## What it shows

- **No duplicate notifications per event.** `POST /events` is idempotent on `external_id`. A test fires 50 concurrent ingests of the same event against one matching rule and gets one event and one notification back. The guarantee lives in PostgreSQL (a unique `external_id` for events, and a partial unique index on `(user_id, rule_id, occurrence_date)` for scheduled rules), not in application locks.
- **Scheduling in each user's own time zone.** The scheduler fires rules at local time, at most once per user, rule and local date, and is tested across midnight and both daylight-saving transitions.
- **Quiet hours.** Notifications raised inside a user's quiet hours, including windows that wrap past midnight, are held until the window ends.
- **Delivery that survives crashes.** Workers lease a notification for 60 seconds. If a worker dies, a recovery loop puts the notification back on the queue. Failed sends retry with backoff (1 s, 2 s) up to 3 attempts, and every attempt is logged.
- **PostgreSQL as the source of truth.** Redis carries only notification ids, so losing Redis costs latency, not data.
- **Safe defaults.** API key checked in constant time (the API won't start without one), Redis rate limiting, strict JSON decoding, and a test that fails if any route is missing from the OpenAPI spec.

## Architecture

```mermaid
flowchart LR
    C[Client] -->|X-API-Key| RL[Rate limiter] --> API[cmd/api]
    API --> PG[(PostgreSQL 16)]
    API -->|notification ids| R[(Redis list)]
    SCH[Scheduler] --> PG
    SCH --> R
    R --> W[cmd/worker<br/>lease 60s]
    W --> S[Mock sender]
    W -->|status, attempt logs| PG
    PG -->|due and unleased| REC[Recovery loop<br/>every 15s] -->|requeue ids| R
```

Sequence, state and data-model diagrams are in [docs/TRD.md](docs/TRD.md).

## Tech stack

Go 1.25, PostgreSQL 16, Redis 7, pgx v5, go-redis v9, Docker Compose, GitHub Actions.

## Run it

```bash
docker compose up -d --build
```

This starts PostgreSQL (host port 15435), Redis (16380), the API on http://localhost:8083 and the worker. Compose sets the API key to `dev-api-key`, for local use only. Seed data comes from `migrations/002_seed.sql`.

Send the key with every application request. This one records an event for the seeded user, which creates a notification:

```bash
curl -X POST http://localhost:8083/events \
  -H "X-API-Key: dev-api-key" \
  -H "Content-Type: application/json" \
  -d '{"user_id":"10000000-0000-0000-0000-000000000001","event_type":"task_completed","external_id":"task-1"}'
```

Then list that user's notifications:

```bash
curl -H "X-API-Key: dev-api-key" http://localhost:8083/users/10000000-0000-0000-0000-000000000001/notifications
```

`/healthz`, `/metrics` and `/openapi.json` need no key. The full API is described at http://localhost:8083/openapi.json.

Reset the demo data with `docker compose down -v`, then start the stack again.

## Tests

| Suite | Command |
| --- | --- |
| Unit | `go test -race ./...` |
| Integration | see below |
| End to end | `E2E_BASE_URL=http://localhost:8083 go test ./tests/e2e -v` (with Compose running) |

Integration tests drop and re-create the schema, so point `TEST_DATABASE_URL` at a throwaway database such as `notifications_test`. With Compose running:

```bash
docker compose exec -T postgres psql -U postgres -c 'CREATE DATABASE notifications_test'
TEST_DATABASE_URL='postgres://postgres:postgres@localhost:15435/notifications_test?sslmode=disable' \
TEST_REDIS_ADDR='localhost:16380' \
  go test -race ./tests/integration -v
```

Without those variables the integration and end-to-end tests are skipped. CI runs gofmt, vet, build and the race tests against PostgreSQL 16 and Redis 7, without the end-to-end suite.

## Configuration

Code defaults, used when a variable is unset:

| Variable | Default |
| --- | --- |
| `HTTP_ADDR` | `:8083` |
| `API_KEY` | none, required by the API |
| `DATABASE_URL` | `postgres://postgres:postgres@localhost:5435/notifications?sslmode=disable` |
| `REDIS_ADDR` | `localhost:16380` |
| `REDIS_PASSWORD` | empty |
| `REDIS_DB` | `0` |
| `QUEUE_NAME` | `notifications:pending` |
| `WORKER_COUNT` | `4` |
| `SCHEDULER_INTERVAL_SECONDS` | `10` |
| `RATE_LIMIT_PER_MINUTE` | `120` |
| `SHUTDOWN_SECONDS` | `10` |

Compose publishes PostgreSQL on 15435, not 5435, so set `DATABASE_URL` if you run the API or worker outside Docker against it.

## Known limits

This is a portfolio service, and these are deliberate gaps:

- Delivery goes through a mock sender. There are no real email, push or in-app providers yet.
- There is no tenant or user scoping: any key holder can read and change any user.
- Notifications are committed before their ids reach Redis. The recovery loop bounds the delay if a push is lost; an outbox would close the gap.
- Retry count and backoff are fixed in the worker, and worker retry and the recovery loop have no direct automated test yet.
- Rate limiting is per client IP, so callers behind one proxy share a budget.

Production next steps (outbox, real providers with delivery receipts, a dead-letter workflow, tenant isolation, OpenTelemetry) are listed in [section 15 of the design doc](docs/TRD.md#15-production-considerations).
