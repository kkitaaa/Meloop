# Notification Service

Consumes events from the durable `meloop.events` topic exchange and stores notifications in Supabase PostgreSQL. It also exposes an authenticated REST API for each user's notification inbox.

## Configuration

Set `DATABASE_URL` to the Supabase PostgreSQL connection string, `RABBITMQ_URL` to the AMQP URL, and `AUTH_SERVICE_URL` to the Auth service URL. The HTTP server listens on `PORT` (default `8088`). For local development, the defaults target PostgreSQL, RabbitMQ, and Auth on `localhost`.

Apply the database schema and migrations in the repository's documented order. The notification service and moderation notification contracts require:

- `supabase/migrations/20260924220938_esquema_inicial.sql` for `USUARIO` and `REPORTE`.
- `supabase/migrations/20261003120000_notification_event_delivery.sql` for notification event IDs and payload data.
- `supabase/migrations/20261029150000_admin_roles_and_rewards.sql` for `USUARIO.rol` and `USUARIO.suspendido`.
- `supabase/migrations/20261126000000_usuario_rol_check.sql` for canonical role values (`usuario`, `moderador`, `admin`).
- `supabase/migrations/20261128120000_event_outbox.sql` for producer services that use the shared Transactional Outbox.

The moderation escalation query expects active administrators to have `rol = 'admin'` and `suspendido = FALSE`.

## HTTP API

All `/notifications` routes require a Bearer session token validated by Auth:

- `GET /notifications?limit=20&offset=0` lists the authenticated user's notifications, newest first. `limit` is capped at 100.
- `PATCH /notifications/{id}/read` marks one of that user's notifications as read. IDs belonging to another user are not exposed.
- `PATCH /notifications/read` marks all unread notifications for the authenticated user as read.

Notification preferences remain managed through `GET` and `PATCH /users/me/notifications/settings` in user-service. Event generation checks those persisted settings before inserting an alert. If a preference row does not yet exist, notifications remain enabled by default, matching user-service defaults.

## Supported events

The consumer binds `post.liked`, `comment.created`, `comment.commented`, `comment.replied`, `friend.requested`, `friend.accepted`, `report.created`, `moderation.action`, `user.level_up`, and `reward.unlocked`.
The consumer binds the following routing keys from the durable `meloop.events` topic exchange:

- Social and content: `post.liked`, `comment.liked`, `like.created`, `comment.created`, `comment.commented`, `comment.replied`, `friend.requested`, `friend.accepted`, and `message.sent`.
- Moderation: `report.created`, `moderation.action`, `moderation.action.applied`, `report.resolved`, and `report.escalated`.
- System: `user.level_up` and `reward.unlocked`.

Messages must be JSON. Field names accept camelCase or snake_case. Use `event_id`/`eventId` or the AMQP `MessageId` as a unique event identifier when identical event bodies can represent different actions. If neither is present, the service derives a stable key from the event name and payload.

- `post.liked`: `user_id`/`userId`, `post_id`/`postId`; the service looks up the publication owner. The post service publishes a unique `event_id`/AMQP `MessageId` and a persistent message so redelivery is idempotent.
- `comment.liked`: `user_id`/`userId`, `comment_id`/`commentId`; the service looks up the comment owner. The post service publishes a unique `event_id`/AMQP `MessageId` and a persistent message.
- `like.created`: `liker_id`, `target_type` (`post` or `comment`), `target_id`, and `target_author_id`; creates a post-like or comment-like notification using the unified likes contract.
- `comment.created`: the post service payload uses `comment_id`, `comment_author_id`, `target_type`, and `target_id`. For `target_type: "post"`, the service looks up the publication owner; for `target_type: "comment"`, it creates a reply notification for the parent comment owner. Placeholder target author IDs are ignored and resolved from PostgreSQL.
- `comment.commented`: `user_id`/`userId`, `post_id`/`postId`; the service looks up the publication owner.
- `comment.replied`: `user_id`/`userId`, `reply_to_id`/`replyToId` (or `parent_comment_id`/`parentCommentId`); the service looks up the parent interaction owner.
- `friend.requested`: `sender_id`, `receiver_id`; the receiver is notified.
- `friend.accepted`: `sender_id`, `receiver_id`; the original sender is notified.
- `message.sent`: `sender_id`, `receiver_id`, and optionally `message_id`; the receiver is notified.
- `report.created`: `actor_id`, `recipient_id`; notifies the selected moderator.
- `moderation.action`: legacy contract using `moderator_id`, `affected_user_id`; notifies the affected user.
- `user.level_up` / `reward.unlocked`: `user_id`; that user is notified.

### Moderation event contracts

All three moderation events use the `ACCION_MODERACION` notification preference. The service persists the event type in `notificacion.tipo`, the target in `notificacion.id_objetivo` when applicable, and the event payload in `notificacion.datos`.

#### `moderation.action.applied`

Sent after the moderation action has been committed. The affected user receives the notification. `affected_user_id` is the authoritative recipient; generic recipient fields are not used to redirect this notification.

Example payload:

```json
{
  "event": "moderation.action.applied",
  "event_id": "moderation-action-001",
  "moderator_id": "moderator-123",
  "affected_user_id": "user-456",
  "action": "suspension",
  "severity": "high",
  "reason": "Incumplimiento de las normas",
  "content_ref": "post-789",
  "ends_at": "2026-12-01T12:00:00Z",
  "report_id": "report-001"
}
```

`moderator_id` is optional notification actor metadata. `content_ref` is used as the notification target; if it is absent, `report_id` is used. The payload **must not contain `reporter_id`** (including an empty or null field). Because the original JSON is stored in `notificacion.datos`, the consumer rejects the event if a `reporter_id` key is present, preventing the affected user from receiving the reporter's identity through notification data.

#### `report.resolved`

Sent when a report has been reviewed. The reporter receives a generic review-completed notification. Notification Service does not accept a recipient from the event payload: it resolves the reporter using `report_id` against `REPORTE.id_reporte` and reads `REPORTE.id_usuario` from PostgreSQL.

Example payload:

```json
{
  "event": "report.resolved",
  "event_id": "report-resolved-001",
  "report_id": "report-001"
}
```

Do not include moderation details or the sanction applied to another user in this event's notification payload. The reporter is only informed that the report was reviewed.

#### `report.escalated`

Sent when a report is escalated for administrator review. The service resolves recipients from PostgreSQL and creates one notification for each active administrator matching `USUARIO.rol = 'admin' AND USUARIO.suspendido = FALSE`. A recipient supplied by the event is not required.

Example payload:

```json
{
  "event": "report.escalated",
  "event_id": "report-escalated-001",
  "report_id": "report-001"
}
```

Each administrator notification uses an idempotency key formed from the event ID and administrator ID (`event_id:admin_id`). Redelivery therefore does not create duplicates for an administrator, while every eligible administrator receives their own row. If no active administrators are found, processing returns a retryable error; normal retry limits apply and exhausted messages are sent to the dead-letter queue.

#### Privacy and producer responsibilities

- Never send `reporter_id` in `moderation.action.applied`. The affected user must not be able to identify who submitted the report.
- `report.resolved` must not reveal the action, severity, reason, or other sanction details applied to the reported user.
- `report.resolved` and `report.escalated` require a valid `report_id`; Notification Service resolves their recipients using PostgreSQL rather than trusting a recipient in the message.
- Moderation Service is responsible for publishing `moderation.action.applied` only after its database transaction commits, and for publishing report lifecycle events using these exact routing keys and payload contracts.

The Notification Service consumer and persistence logic support these moderation contracts. The Moderation Service producer is a separate implementation; adding a consumer binding does not itself publish these events.

## Delivery guarantees

Processed messages are acknowledged after the database write or when the matching preference is disabled. Invalid events and permanent database constraint failures are rejected and routed to `notification.events.dead`. Transient failures are forwarded to durable TTL retry queues with delays of 1, 5, and 30 seconds; retries use publisher confirms, and messages that exceed three attempts are dead-lettered.

Notification persistence is idempotent through the unique `id_evento` value. For `report.escalated`, the administrator ID is appended to the event ID so each administrator receives at most one notification for the same escalation.

## Run and test

From this directory:

```powershell
go test ./...
$env:DATABASE_URL = "<Supabase PostgreSQL connection string>"
$env:RABBITMQ_URL = "amqp://guest:guest@localhost:5672/"
$env:AUTH_SERVICE_URL = "http://localhost:8083"
go run .
```

### Integration tests with RabbitMQ and PostgreSQL

The integration tests are skipped unless `TEST_DATABASE_URL` and `TEST_RABBITMQ_URL` are set. `TEST_DATABASE_URL` must point to an isolated test database whose database name contains `test`; do not point these tests at a development or production database because they create and delete test records.

From this directory, for example:

```powershell
$env:TEST_DATABASE_URL = "postgres://meloop_test:meloop_test@localhost:5433/meloop_test?sslmode=disable"
$env:TEST_RABBITMQ_URL = "amqp://meloop_test:meloop_test@localhost:5673/"
go test -v ./messaging ./repositories
```

- `TestRabbitMQDeliveryPersistsNotificationInPostgres` publishes a `friend.requested` event through a real RabbitMQ exchange, consumes it with manual acknowledgement, and verifies the notification row in PostgreSQL.
- `TestRabbitMQModerationEventsPersistNotificationsInPostgres` verifies `moderation.action.applied`, `report.resolved`, and `report.escalated` through RabbitMQ and PostgreSQL. It checks the affected user and reporter recipients, reporter-ID privacy, active administrator fan-out, and duplicate suppression for repeated escalations.
- `TestNotificationPersistenceAndReadState` checks notification persistence, preference filtering, and read-state updates against PostgreSQL.

Unit tests cover event field resolution, supported event/preference mappings, retry scheduling, malformed event rejection, and dead-letter routing without waiting for TTL queues.

### End-to-end k6 test

The repository-root `notification_k6_test.js` registers two temporary users, publishes supported notification event routes through RabbitMQ's management HTTP API, checks delivery in the authenticated inbox, and republishes one event to verify deduplication. It requires a running API Gateway, Auth and Notification services, RabbitMQ with the management plugin, and a database with the notification migration applied.

Run it from the repository root in PowerShell:

```powershell
$env:RABBITMQ_USER = "<RabbitMQ user>"
$env:RABBITMQ_PASSWORD = "<RabbitMQ password>"
k6 run .\notification_k6_test.js
```

Optional settings: `BASE_URL` (default `http://localhost:8080`), `AUTH_URL` (default `http://localhost:8083`), `POST_SERVICE_URL` (default `http://localhost:8084`), `RABBITMQ_MANAGEMENT_URL` (default `http://localhost:15672`), `RABBITMQ_VHOST` (default `/`), `VUS` and `ITERATIONS` (default one end-to-end flow), and `POLL_TIMEOUT_SECONDS` (default 15). The test creates users, a post, comments, and notification records in the configured test environment. Comment and like events omit recipient fields so Post Service records and PostgreSQL owner lookups are exercised.

Publish a test event to the `meloop.events` exchange with routing key `user.level_up` and payload `{"eventId":"test-level-001","userId":"<existing-user-id>","level":2}`. Verify a row in Supabase with `tipo = 'user.level_up'`, the target `id_usuario`, `leida = false`, and `id_evento = 'test-level-001'`. Publish it again with the same ID to verify that it is not duplicated.

## Producer delivery limit

Post Service post creation, post likes, comment likes, comments, and replies, plus Social Service friendship requests and acceptances, are written to `event_outbox` in the same PostgreSQL transaction as the business change. Background dispatchers publish persistent messages with publisher confirms and mandatory routing, retrying failures with progressive delays. The unique event ID makes redelivery idempotent. Set `OUTBOX_MAX_RETRY_DELAY` to a Go duration such as `3m` to configure the retry ceiling; events remain pending after repeated failures.

Social Service cancels its Outbox dispatcher on SIGINT/SIGTERM and waits for it to stop before closing the PostgreSQL pool.
