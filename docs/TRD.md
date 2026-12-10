# Technical Requirements Document: Personalized Notification Engine

| Field | Value |
| --- | --- |
| Status | Draft |
| Date | 2026-11-08 |
| Owner | dinailman |
| Repository | `git@github.com:dinailman/notification-engine-personalized.git` |
| Related | [README](../README.md), [OpenAPI](../internal/handlers/openapi.json) |

## 1. Purpose and scope

**Problem.** Engagement products need timely, relevant reminders without spamming users or notifying twice for one event. The service stores preferences and rules, evaluates scheduled and event-driven triggers in each user's time zone, respects quiet hours, queues delivery, and records every attempt.

**In scope.**
- Users with time zone, active flag and optional quiet hours.
- Per-channel preferences for email, push and in-app, daily or weekly.
- Scheduled and event-driven rules with templated subject and body.
- Idempotent event ingestion by `external_id`.
- A Redis queue, a separate worker with a mock sender, retries and attempt logs.
- API key authentication, Redis rate limiting, analytics, health, metrics, OpenAPI.

**Out of scope** (listed under production considerations).
- Real email, push and in-app providers.
- An outbox, Kafka, dead-letter workflow.
- Tenant isolation and role-based authorisation.
- Provider delivery webhooks and OpenTelemetry.

## 2. Actors and use cases

| Actor | Use cases |
| --- | --- |
| Product backend | Create users and rules, ingest events, read notifications and analytics |
| Worker | Deliver queued notifications, retry, recover expired leases |
| Scheduler | Fire scheduled rules at local time |
| Operator | Health, metrics, OpenAPI |

## 3. Functional requirements

### Users and preferences
- **FR-01 Users.** Create, read and update users with email, name, IANA time zone, active flag and preferences. Email is unique.
- **FR-02 Quiet hours.** Optional `HH:MM` start and end in local time, both or neither, wrapping past midnight. Half windows are rejected by validation and a database CHECK.
- **FR-03 Preferences.** Read and replace a user's channel preferences.

### Rules
- **FR-04 Rule CRUD.** Create and list rules per user, update and delete by id.
- **FR-05 Rule types.** `event` rules require `event_type`. `scheduled` rules require `scheduled_time` and `frequency`. Enforced by a CHECK constraint.
- **FR-06 Templates.** Subject and body templates shall support placeholders such as `{{event_type}}`.

### Events and notifications
- **FR-07 Event ingestion.** `POST /events` shall store the event, match enabled event rules and enabled channel preferences, create pending notifications and push their ids to Redis.
- **FR-08 Idempotency.** `external_id` is unique. Concurrent ingestion of one id shall produce one event and one notification, and every caller resolves to the same result.
- **FR-09 Quiet-hour deferral.** A notification raised inside quiet hours shall be held until the window ends and returned under `deferred_notification_ids`.
- **FR-10 Scheduled rules.** The scheduler shall run every `SCHEDULER_INTERVAL_SECONDS`, default 10, claim the window since the previous tick in each user's time zone, and create at most one notification per user, rule and local date. On a DST fall-back the rule fires once. On spring-forward it fires at the jump.
- **FR-11 Delivery.** Workers shall lease a notification for 60 seconds, send through the mock sender, and mark it `sent` with an attempt log row.
- **FR-12 Retries.** A failed send shall be retried with backoff of `2^(attempt-1)` seconds, up to 3 attempts, then marked `failed`. A body containing `fail_delivery` forces failure.
- **FR-13 Lease recovery.** A recovery loop shall periodically requeue pending notifications whose lease expired.
- **FR-14 Reads.** List a user's events and notifications, read one notification and its attempt logs.

### Analytics and operations
- **FR-15 Analytics.** `GET /analytics/notifications` with `from`, `to` and optional `channel` shall return `total_sent`, `by_day`, `by_user` and `by_channel`.
- **FR-16 Operations.** `/healthz`, `/metrics` and `/openapi.json` are served without an API key.

## 4. Non-functional requirements

- **NFR-01 Source of truth.** PostgreSQL owns all state. Redis carries only notification ids, so losing Redis costs latency, not content.
- **NFR-02 Database-enforced idempotency.** Unique `external_id` and a partial unique index on `(user_id, rule_id, occurrence_date)`.
- **NFR-03 Authentication.** Application routes require `X-API-Key`, compared in constant time. The API refuses to start without `API_KEY`, and the middleware returns 503 rather than passing requests if the key is ever empty.
- **NFR-04 Rate limiting.** Redis-backed per-client-IP limit, default 120 requests per minute, with a TTL always set on counters.
- **NFR-05 Input safety.** Unknown JSON fields and multiple JSON values are rejected. Malformed UUIDs are rejected in paths and bodies.
- **NFR-06 OpenAPI completeness.** A test asserts every registered route is documented and every `$ref` resolves.
- **NFR-07 Graceful shutdown** within `SHUTDOWN_SECONDS`, default 10.
- **NFR-08 CI.** GitHub Actions runs vet, build and race tests against PostgreSQL 16 and Redis 7, excluding E2E.

## 5. Architecture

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
    REC[Lease recovery loop] -->|requeue expired| R
```

## 6. Tech stack

| Component | Version |
| --- | --- |
| Go | 1.25 |
| jackc/pgx | v5.10.0 |
| redis/go-redis | v9.22.0 |
| PostgreSQL | 16 alpine |
| Redis | 7 alpine |

## 7. Data model

Defined in `migrations/001_init.sql` and `migrations/003_quiet_hours.sql`, seeded by `migrations/002_seed.sql`.

| Table | Key constraints |
| --- | --- |
| users | email unique; quiet-hours CHECK requiring both or neither |
| notification_preferences | user FK; channel and frequency CHECKs |
| notification_rules | user FK; trigger type, frequency and channel CHECKs; CHECK pairing trigger type with required fields |
| events | user FK; `external_id` unique; index on `(user_id, occurred_at DESC)` |
| notifications | user, rule and event FKs; status pending, sent or failed; partial unique `(user_id, rule_id, occurrence_date)`; indexes on `(status, next_attempt_at)` and `(user_id, created_at DESC)` |
| notification_logs | notification FK; status sent or failed; unique `(notification_id, attempt_number)` |

## 8. Interfaces

Routes registered in `cmd/api/main.go`.

| Method | Path |
| --- | --- |
| POST | /users |
| GET, PATCH | /users/{id} |
| GET, PUT | /users/{id}/preferences |
| POST, GET | /users/{id}/rules |
| PATCH, DELETE | /rules/{id} |
| POST | /events |
| GET | /users/{id}/events |
| GET | /users/{id}/notifications |
| GET | /notifications/{id} |
| GET | /notifications/{id}/logs |
| GET | /analytics/notifications |
| GET | /healthz, /metrics, /openapi.json |

## 9. External dependencies

None in this version. Delivery uses an in-process mock sender.

## 10. Configuration

Loaded in `internal/config/config.go`. There is no `.env.example`. Compose sets `API_KEY=dev-api-key`.

| Variable | Code default | Purpose |
| --- | --- | --- |
| HTTP_ADDR | :8083 | Listen address |
| API_KEY | none, required by the API | Shared API key |
| DATABASE_URL | localhost notifications database | PostgreSQL |
| REDIS_ADDR, REDIS_PASSWORD, REDIS_DB | localhost:16380, empty, 0 | Redis |
| QUEUE_NAME | notifications:pending | Redis list |
| WORKER_COUNT | 4 | Worker concurrency |
| SCHEDULER_INTERVAL_SECONDS | 10 | Scheduler tick |
| RATE_LIMIT_PER_MINUTE | 120 | Rate limit |
| SHUTDOWN_SECONDS | 10 | Shutdown drain |

## 11. Deployment and operations

- `docker compose up -d --build` starts PostgreSQL on host port 15435, Redis on 16380, the API on 8083 and the worker.
- Reset demo data with `docker compose down -v`.
- Integration tests drop and re-apply the schema, so they must target a throwaway database such as `notifications_test`.

## 12. Testing and verification

| Suite | Command | What it proves |
| --- | --- | --- |
| Unit | `go test -race ./...` | API key middleware, decoding, quiet-hours validation and wrap, UUID validation, date ranges, template rendering, rule validation, OpenAPI coverage |
| Integration | `TEST_DATABASE_URL=… TEST_REDIS_ADDR=… go test -race ./tests/integration -v` | 50 concurrent ingests yield one notification; quiet-hour deferral for event and scheduled rules; local-time scheduling across midnight and both DST transitions; per-key rate limiting with TTL |
| E2E | `E2E_BASE_URL=http://localhost:8083 go test ./tests/e2e -v` | Event-to-notification lifecycle; quiet hours hold delivery |

Integration tests are skipped unless `TEST_DATABASE_URL` is set.

## 13. Constraints, assumptions and open issues

- **No tenant or user scoping.** Any key holder can read and modify any user, rule and notification.
- **Rate limiting is per client IP**, so callers behind one proxy share a budget.
- **Dual write.** Notifications are committed before their ids are pushed to Redis. The lease recovery loop bounds the delay if a push is lost, rather than an outbox.
- Mock sender only. No real providers or delivery receipts.
- Retry count and backoff are hardcoded in the worker, not configurable.
- No automated test covers worker retry or lease recovery directly.

## 14. Traceability

| Requirement | Code | Test |
| --- | --- | --- |
| FR-01, FR-04, FR-14 | `internal/handlers/server.go`, `internal/repositories/postgres.go` | `tests/e2e/api_flow_test.go` (create paths and notification reads only) |
| FR-03 | `internal/handlers/server.go`, `internal/repositories/postgres.go` | None |
| NFR-05 | `internal/handlers/server.go`, `internal/repositories/postgres.go` | `internal/handlers/server_test.go` |
| FR-02, FR-09 | `internal/rules/quiet_hours.go` | `internal/rules/quiet_hours_test.go`, `tests/integration/quiet_hours_test.go` |
| FR-05, FR-06 | `internal/rules/rules.go` | `internal/rules/rules_test.go` |
| FR-07, FR-08, NFR-02 | `internal/repositories/postgres.go` | `tests/integration/idempotency_test.go` |
| FR-10 | `internal/scheduler/scheduler.go` | `tests/integration/scheduler_test.go` |
| FR-11 | `internal/worker/worker.go`, `internal/sender/mock.go` | `tests/e2e/api_flow_test.go` |
| FR-12, FR-13 | `internal/worker/worker.go`, `internal/sender/mock.go` | None (see section 13) |
| FR-15 | `internal/handlers/server.go` | `internal/handlers/server_test.go` (date-range validation only) |
| NFR-03 | `internal/handlers/server.go`, `internal/config/config.go` | `internal/handlers/auth_test.go`, `internal/config/config_test.go` |
| NFR-04 | `internal/queue/redis.go` | `tests/integration/ratelimit_test.go` |
| NFR-06 | `internal/handlers/openapi.go` | `internal/handlers/openapi_test.go` |
