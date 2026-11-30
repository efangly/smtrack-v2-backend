# Migrate legacy smtrack-device → SMtrack v2 backend

## Going live without parallel run: use `legacy-backfill`

For a one-off move of metadata only (log and notification history start fresh in v2), use
`node dist/cli/legacy-backfill`, not the script described below. It sets `tenantId`, converts time
explicitly (`createAt`/`updateAt` are Bangkok wall-clock values and lose 7 hours; `installDate` and
`expire` are already UTC), and opens the source database read-only.

1. Point `DATABASE_URL` at an **empty** database and run `npx prisma migrate deploy`.
   Do not point it at a database that an older app version is serving: pending migrations rename
   columns and delete duplicate log rows.
2. Freeze device, probe and configuration edits in the legacy system.
3. `SOURCE_DATABASE_URL=... DATABASE_URL=... REDIS_URL=... node dist/cli/legacy-backfill`
4. Verify: `node dist/cli/legacy-reconcile --skip-logs` (same two database variables).
   A legacy device with two probes on one channel is reported as an error: v2 keeps one probe per
   channel (the one with the later `createAt`), so fix the legacy data and migrate again.

Re-running is only safe while nothing has been deleted or swapped in the legacy system: it does not
see deletions, and its last-writer-wins relies on the legacy `updateAt`. To pick up such changes,
start again from an empty database.

One-shot script that copies device metadata from the legacy
[smtrack-device](https://github.com/efangly/smtrack-device) database into this project's
schema. Run it once against an empty/fresh target database.

> **Superseded for the parallel-run period.** Continuous legacy sync ([ADR-0007](../../docs/adr/0007-legacy-sync-one-way-via-rabbitmq-snapshots.md))
> loads metadata with `legacy-relay/sql/02-snapshot.sql` through the relay instead (ADR-0008), which goes through the
> same code as live changes, sets `tenantId` from `hospital`, and can be re-run safely.
> Use this script only for a one-off copy without sync. The full sequence is in `docs/legacy-sync-contract.md` §5.

## What gets migrated

| Legacy table | New table(s) |
|---|---|
| `Devices` | `Hardware` (physical box) + `Devices` (installation point) + `DeviceAssignments` (initial assignment linking them) |
| `Probes` | `Probes` |
| `Configs` | `Configs` |
| `Repairs` | `Repairs` |
| `Warranties` | `Warranties` |

### Why `Devices` becomes three tables

The legacy schema treated "the box" and "the installation point" as the same row. v2 splits
them: `Hardware` is the physical unit (keyed by `serial`), `Devices` is the installation point
(keyed by `staticName`), and `DeviceAssignments` records which box is/was installed where and
when — this is what lets a repaired box get moved to a different installation point later
without losing its telemetry history. See the comments above each model in
`prisma/schema.prisma` for the full rationale.

Every migrated device gets exactly one `DeviceAssignments` row: `startedAt` = the legacy
`installDate` (falling back to `createAt`), `endedAt = null` (still installed), `reason =
"migrated from legacy system"`.

## What is explicitly NOT migrated

- **`hospitalName`, `wardName`** on legacy `Devices` — display names have no place in the new
  schema and are dropped on purpose rather than stuffed into `remark`.
- **`hospital`** is *not* migrated by this script, but it is the auth-service tenant ID, so
  legacy sync (`legacy-backfill` / the consumer) maps it straight to `tenantId` (ADR-0004 note,
  ADR-0007). After running this script instead, fill `tenantId` with `npm run backfill:tenant`.
- **`LogDays`** (historical time-series telemetry) — out of scope for this script, since it can
  be a very large table and the two `LogDays` schemas are structurally close enough to move
  with a plain SQL copy instead of an app-level script. If you need it:
  1. `log_days` is unique on `(serial, probe, send_time)` (migration
     `20261108000000_log_days_idempotent_ingest`), so a plain `COPY` into it aborts on the first
     row that legacy sync already delivered. Load into a staging table and insert with
     `ON CONFLICT DO NOTHING` instead:
     ```sql
     CREATE TEMP TABLE logdays_stage (LIKE log_days INCLUDING DEFAULTS);
     -- \copy logdays_stage (...) FROM 'logdays.csv' WITH (FORMAT csv, HEADER)
     INSERT INTO log_days SELECT * FROM logdays_stage ON CONFLICT DO NOTHING;
     ```
     Export from the legacy DB with `\copy (SELECT ... FROM "LogDays") TO 'logdays.csv' CSV HEADER`,
     selecting columns in the target order (step 2 explains the extra `device_id` column).
  2. The target's `log_days` table adds one nullable column vs. the legacy one: `device_id`
     (the installation point at ingest time — see schema comment). After loading the raw rows
     into `log_days`, backfill it per serial from the `Devices.serial` pointer:
     ```sql
     UPDATE log_days l SET device_id = d.id
     FROM devices d WHERE d.serial = l.serial AND l.device_id IS NULL;
     ```
     This assumes no box was reassigned during the historical window you're importing — true
     for a first cutover since assignment history didn't exist in the legacy system.
  3. Re-run `SELECT create_hypertable(...)` compatible steps only if importing into a fresh
     table outside the existing hypertable range; otherwise a normal `INSERT`/`COPY` into the
     already-hypertable `log_days` table works as-is.
- **Notifications** — the legacy schema has no `Notifications` table, so there's nothing to
  bring over.

## Prerequisites

1. Target database: run migrations first so the schema exists and is empty of device data:
   ```bash
   npx prisma migrate deploy
   ```
2. Source database: read-only access is enough — the script never writes to it. A read-only
   DB user, or a restored copy of the legacy DB, is recommended so a mistaken run can't touch
   production data.
3. Env vars (e.g. in `.env`, or exported in your shell for this one run):
   ```env
   SOURCE_DATABASE_URL=postgresql://readonly_user:pass@legacy-host:5432/smtrack_device
   DATABASE_URL=postgresql://postgres:postgres@new-host:5432/smtrack   # already in .env for this project
   ```

## Running it

```bash
npx ts-node scripts/migrate-legacy/migrate-legacy-device.ts
```

Optionally add a shortcut to `package.json`:

```json
"migrate:legacy": "ts-node scripts/migrate-legacy/migrate-legacy-device.ts"
```

The script logs a `created`/`duplicate`/`skipped` count per table as it goes. `skipped` rows are
ones whose legacy foreign key (`sn` for Probes/Configs, `devName` for Repairs/Warranties) didn't
match any migrated device — the row and reason are logged individually so you can decide whether
to investigate or ignore (e.g. leftover rows for a device that was already deleted upstream).
`duplicate` rows are ones that already exist in the target (see below) and were left untouched.

**Re-syncable, not idempotent-by-overwrite**: running it again against a target that already has
some or all of the legacy rows is safe — each table checks for an existing row before inserting
and skips it (counted as `duplicate`) instead of failing on a unique constraint or inserting a
duplicate. Existing rows are never updated, only newly-seen legacy rows are inserted. The dedupe
key per table:

| Table | Dedupe key |
|---|---|
| `Devices` | `staticName` (also skips the paired `DeviceAssignments` row) |
| `Probes` | `(deviceId, channel)` |
| `Configs` | `deviceId` (1:1) |
| `Repairs` | `seq` (copied verbatim from the legacy row, unique in the target) |
| `Warranties` | `(serial, devName, createAt)` — the target has no dedicated unique/legacy-id field, so this composite (copied verbatim from legacy) is used as a best-effort identity |

`Hardware` was already idempotent before this (`upsert` on `serial`) and stays that way.

## Verifying after the run

Row counts should match between source and target (adjusting for skipped rows):

```sql
-- legacy
SELECT count(*) FROM "Devices";
SELECT count(*) FROM "Probes";
SELECT count(*) FROM "Configs";
SELECT count(*) FROM "Repairs";
SELECT count(*) FROM "Warranties";

-- new
SELECT count(*) FROM devices;
SELECT count(*) FROM hardware;
SELECT count(*) FROM device_assignments WHERE ended_at IS NULL;
SELECT count(*) FROM probes;
SELECT count(*) FROM configs;
SELECT count(*) FROM repairs;
SELECT count(*) FROM warranties;
```

Spot-check one device end-to-end:

```sql
SELECT d.static_name, d.serial, h.serial AS hardware_serial, h.firmware, a.started_at, a.ended_at
FROM devices d
JOIN hardware h ON h.serial = d.serial
JOIN device_assignments a ON a.device_id = d.id AND a.ended_at IS NULL
WHERE d.static_name = '<some legacy staticName>';
```

## Migrate legacy MongoDB backup (`migrate-legacy-backup.ts`)

Second script, run **after** `migrate-legacy-device.ts` (it depends on `Devices.serial` already
being populated). Source is the MongoDB used by
[smtrack-backup](https://github.com/efangly/smtrack-backup) — a write-only shadow copy of three
legacy Postgres tables (`LogDays`, `Notifications`, `TempLogs`), mirrored into Mongo collections
`logdays`, `notifications`, `templogs` via RabbitMQ events. There is no restore/list API in that
repo, just raw collections to read.

| Mongo collection | Destination |
|---|---|
| `notifications` | live `notifications` table (direct insert) |
| `logdays` | **S3 archive pipeline** (`src/backup`) — one CSV.gz + `ArchiveExport` row per month, same shape as a normal monthly export, not the live `LogDays` table |
| `templogs` | **skipped** — no target model exists for the `mcuId`-keyed legacy `TempLogs` entity |

### Notifications

- Drops the Mongo-only denormalized `staticName` field; `deviceId` is resolved by joining the
  doc's `serial` against `Devices.serial` (populated by the device migration).
- Sets `deliveredSse`/`deliveredFcm` to `true` — these notifications were already delivered by the
  legacy system, so they shouldn't look pending in the new one.
- Skips (with a `console.warn`) any doc whose `serial` doesn't match a migrated device.
- **Not idempotent**: the Mongo schema doesn't declare `id` as a stored field, so re-running
  creates duplicate rows. Don't run twice against the same target.

### LogDays → archive

- Groups Mongo `logdays` by month (`sendTime`), and for each month streams a CSV in the same
  column order (`LOG_DAYS_COLUMNS` from `src/backup/archive-export.service.ts`) as a normal
  monthly export, gzips it, uploads to the same S3/MinIO bucket, writes the matching
  `.meta.json`, and upserts an `ArchiveExport` row — so migrated months are indistinguishable from
  normal exports to the rest of the app (`GET /backup/months`, restore, etc.).
- **`id` caveat**: the legacy Mongo schema doesn't declare `id` as a `@Prop`, though the DTO
  accepted one — inspect a few real documents before running for real to see whether the original
  Postgres UUID survived. The script uses `doc.id` when it's a valid UUID, otherwise mints a new
  one with `randomUUID()`.
- **Guarded, not idempotent-by-overwrite**: before writing a month, the script checks whether that
  month's archive object already exists in S3 and skips it (logs a warning) unless you pass
  `--force`. This is to stop a rerun (or a mistaken run against a target that already has live
  exports) from silently clobbering a real monthly export.
- Verifies the uploaded row count against the Mongo count for that month before committing the
  `ArchiveExport` row; deletes the partial object and throws on mismatch.

### Prerequisites

- `ARCHIVE_S3_*` env vars must already be configured — this script uploads to the exact same
  bucket the app's `src/backup` module uses for normal monthly exports.
- `MONGO_BACKUP_URL` — connection string to the legacy Mongo instance (read-only access is enough).
- Run `migrate-legacy-device.ts` first so `Devices.serial` is populated for the join.

### Running it

```bash
npx ts-node scripts/migrate-legacy/migrate-legacy-backup.ts
# or, to overwrite months that already have an archive object in S3:
npx ts-node scripts/migrate-legacy/migrate-legacy-backup.ts --force
```

### Verifying after the run

```sql
-- notifications
SELECT count(*) FROM notifications;

-- logdays: compare against summed rowCount across the newly-created ArchiveExport rows
SELECT sum(row_count) FROM archive_export;
```

In Mongo, for comparison: `db.notifications.countDocuments()` and `db.logdays.countDocuments()`
(adjusting for skipped rows logged during the run).

## Migrate legacy firmware drive (`migrate-firmware.ts`)

Third script, independent of the other two. Source is the legacy file-drive service at
`https://drive.siamatic.co.th` (`GET /api/drive` lists files as `{ fileName, filePath, fileSize,
createDate }`; each file itself is downloaded from `{filePath}` on the same host — both endpoints
need the same bearer token). Destination is this project's `Firmwares` table + the `firmware.s3`
MinIO bucket (same bucket/service the app's `src/firmware` module uses for normal admin uploads).

### Field mapping

- `version` = `fileName` with its extension stripped (e.g. `eTEMPV2.1.5a_MAIN.bin` →
  `eTEMPV2.1.5a_MAIN`). The legacy filenames aren't consistent semver, so the bare filename is
  used as-is — it's already unique across the drive and satisfies `Firmwares.version`'s `@unique`
  constraint without needing to parse a version scheme. This includes non-OTA support files
  (`bootloader.bin`, `partitions.bin`) — everything on the drive is imported, no filtering.
- `createAt`/`updateAt` = the original `createDate` from the drive API, **not** migration run
  time — `GET /firmware/latest` (`orderBy createAt desc`) depends on this to resolve to whichever
  file was actually newest on the legacy drive.
- `checksum` = sha256 computed locally from the downloaded bytes (the drive API's `fileSize` is
  just a human-readable string like `"1.72MB"`, not reliable enough to verify against — only
  checked for non-empty).
- `fileKey` follows the exact same convention as a normal admin upload:
  `` `firmware/${randomUUID()}${extname(fileName)}` `` via `FirmwareStorageService` — migrated rows
  are indistinguishable from rows created through the API.

### Guarded, not idempotent-by-overwrite

Before downloading each file, the script checks whether a `Firmwares` row with that `version`
already exists and skips it if so (logged). `Firmwares.version` is treated as immutable once
created (same convention as `firmware.service.ts` `update()`), so re-running is safe — already
migrated versions are never re-uploaded or overwritten. A changed file on the drive under the same
filename would need a new version/manual handling, not something this script resolves.

### Prerequisites

```env
DRIVE_API_URL=https://drive.siamatic.co.th   # default if unset
DRIVE_API_TOKEN=<bearer token>
```

- `FIRMWARE_S3_*` (or `ARCHIVE_S3_*` fallback) env vars must already be configured — this script
  uploads to the exact same bucket the app's `src/firmware` module uses.
- Never commit a real `DRIVE_API_TOKEN` — it's a short-lived bearer token for the legacy drive
  service, put it in `.env` or export it for the one-off run only.

### Running it

```bash
npx ts-node scripts/migrate-legacy/migrate-firmware.ts
```

### Verifying after the run

```sql
SELECT count(*) FROM firmwares;
SELECT version, file_name, file_size, checksum, create_at FROM firmwares ORDER BY create_at DESC LIMIT 5;
```

Newest `create_at` should match the drive API's newest `createDate`. Spot-check
`GET /firmware/latest` and `GET /firmware/download/:version` on the running app resolve correctly.
