---
status: accepted
---

# Rewrite the backend in Go Fiber + GORM before cutover

The v2 backend moves from NestJS + Prisma to Go (Fiber, GORM), laid out hexagonally like the auth
service, and the rewrite happens **before** cutover. The HTTP API, MQTT topics and RabbitMQ
message shapes stay exactly as they are, so the dashboard and mobile app do not change. Cutover
waits until the Go service passes the same black-box tests as the NestJS one.

Legacy sync, the legacy CLIs and the relay are **not** ported. They are deleted at cutover, and
ordering mistakes there lose data permanently ([ADR-0008](./0008-legacy-sync-outbox-relay.md)).
The NestJS image keeps running them as a worker beside the Go service, so the database schema and
the Redis keys it shares with that worker stay frozen until cutover.

## Considered Options

- **Rewrite after cutover.** One large change to a live system at a time, and nothing temporary to
  keep running. Recommended during planning, but not chosen.
- **Port legacy sync to Go as well.** Rejected: about 3,000 lines that would live only until
  cutover.

Steps and risks: [go-migration-plan.md](../go-migration-plan.md).
