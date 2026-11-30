# Legacy metadata comes from a database outbox, and a box change is its own event

ADR-0007 decided the shape of legacy sync (one-way, full-row snapshots over RabbitMQ) but no publisher existed. The publisher is a set of triggers on the `smtrack-device-service` database writing to `legacy_outbox`, plus a small relay (`src/legacy-relay/`, SQL in `legacy-relay/sql/`) that sends one source transaction at a time to `legacy.sync` and deletes the rows only after the broker confirms them.

## Why triggers instead of publishing from the application

- That database is written from many places (device, probe, configs, adjust, repair, warranty and consumer code, including nested creates, `updateMany` and cascading deletes). A publish call per site would miss some, and would not be atomic with the write.
- `updateAt` there cannot order changes: some writes store Bangkok clock time as if it were UTC, others let Prisma store real UTC. The relay sends the outbox's `occurred_at` as `updateAt`, so last-writer-wins uses one clock.

## Why `legacy.device.swapped` exists

ADR-0007 assumed a box change creates a new device row with the same `staticName`. The real `changeDevice` moves `staticName` between two existing rows (one row per box). As per-row snapshots, v2 renamed the install point that held all the history to a random name, moved the real name to the other box's empty point, and set `probe_id` to NULL on old logs, while reporting every message as applied. A test reproduced this before the fix. The relay now detects a `staticName` moving between rows within one transaction and sends a single swap event, ahead of the other events of that transaction.

## Why a failed sync message blocks the queue

ADR-0007 sent a failed message to a DLQ and carried on. With ordered change events this is unsafe. In a test on real Postgres and RabbitMQ, the swap message was dead-lettered while the messages behind it were applied: the install point was renamed to a random name, the probe deletes that the swap should have neutralised removed its probes, and `probe_id` on old logs became NULL. Replaying the swap afterwards did not restore them, and a metadata comparison still reported a match. So a failing `legacy.*` message is now requeued with backoff and nothing behind it is processed. The price is that one message that can never succeed stops the sync until someone fixes the cause or runs `legacy-dlq skip`. Dead-lettered sync messages must not be replayed. Runtime queues keep the dead-letter-and-replay behaviour, because their events do not depend on order in this way.

## Consequences

- The triggers run inside the legacy system's own transactions: a broken trigger breaks production writes. Rehearse on a copy and keep `99-uninstall.sql` ready.
- The outbox holds Wi-Fi passwords and device tokens. Only the relay role may read it, and payloads must not be logged.
- The outbox is outside the legacy Prisma schema; `prisma db push` or `migrate reset` there would drop it.
- One relay instance only (enforced with an advisory lock). Delivery is at-least-once.
- Runtime events (`device-log`, `device-notification`, `device-online`/`offline`) keep going straight into v2's queues, as the legacy services already do. This replaces ADR-0007's statement that everything goes through the exchange. Those queues get a dead-letter queue by broker policy.
- During the parallel run v2 sets `NOTIFICATION_PUSH_ENABLED=false`, because the legacy system still sends the pushes.
- Every legacy device row, including spare boxes, is an install point in v2, so that both sides of a swap can be matched.
