/**
 * เติมแจ้งเตือนย้อนหลังจาก DB smtrack-log ของระบบเดิมเข้า v2
 *
 *   node dist/cli/legacy-notification-backfill --from=2026-12-05T15:10:49Z [--to=...] [--dry-run] [--concurrency=8]
 *
 * - ช่วงเป็นเวลา UTC `[from, to)` อ่านอย่างเดียวฝั่งระบบเดิม (transaction read-only)
 * - เติมเฉพาะแถวที่ v2 ยังไม่มี `source_id` นั้น (กันซ้ำด้วย `(source_id, create_at)` เหมือนทางรับสด) รันซ้ำได้ปลอดภัย
 * - ⚠️ แถวที่ v2 รับไว้ก่อนที่ต้นทางจะส่ง `sourceId` มี `source_id` เป็น NULL จับคู่ด้วยวิธีนี้ไม่ได้
 *   ถ้าช่วงที่เลือกทับกับแถวแบบนั้น จะเติมซ้ำ — เลือก `--from` ให้เริ่มหลังแถวสุดท้ายที่ไม่มี source_id
 * - ไม่ fan-out (MQTT/SSE/FCM) และไม่พิมพ์ข้อความแจ้งเตือนออก log (มีแต่จำนวนและ id)
 *
 * env: SOURCE_LOG_DATABASE_URL (smtrack-log), DATABASE_URL (v2)
 * exit code: 0 = ครบ, 1 = มีแถวที่เติมไม่ได้, 2 = ใช้ผิด
 */
import 'reflect-metadata';
import 'dotenv/config';
import { NestFactory } from '@nestjs/core';
import { Logger } from '@nestjs/common';
import { Pool, QueryResult, types } from 'pg';
import { LegacyNotificationBackfillCliModule } from './legacy-notification-backfill.module';
import { PrismaService } from '../prisma/prisma.service';
import { Prisma } from '../generated/prisma/client';
import { DeviceAssignmentService } from '../device/device-assignment.service';
import { ProbeResolverService } from '../probe/probe-resolver.service';
import { LegacyNotificationDto } from '../consumer/dto/legacy-notification.dto';
import { validatePayload } from '../consumer/validate-payload.util';
import { deriveProbeChannel } from '../consumer/notification-consumer.controller';
import { classifyNotification } from '../notification/notification-classifier.util';
import { LEGACY_WALL_CLOCK_OFFSET_HOURS } from '../legacy-sync/legacy-time';
import { parseUtcTimestamp } from './legacy-reconcile';
import {
  legacyNotificationBatchSql,
  legacyNotificationRowToPayload,
  parseNotificationBackfillArgs,
} from '../legacy-sync/legacy-notification-backfill';

const BATCH = 1000;

interface LegacyRow {
  id: string;
  serial: string;
  message: string;
  detail: string | null;
  createAt: Date;
}

async function main(): Promise<number> {
  const logger = new Logger('LegacyNotificationBackfill');
  const args = parseNotificationBackfillArgs(process.argv.slice(2), new Date());
  if ('error' in args) {
    console.error(args.error);
    return 2;
  }
  if (!process.env.SOURCE_LOG_DATABASE_URL || !process.env.DATABASE_URL) {
    console.error('SOURCE_LOG_DATABASE_URL and DATABASE_URL are required');
    return 2;
  }

  types.setTypeParser(types.builtins.TIMESTAMP, parseUtcTimestamp);
  const source = new Pool({
    connectionString: process.env.SOURCE_LOG_DATABASE_URL,
    options: '-c default_transaction_read_only=on',
  });
  const v2 = new Pool({ connectionString: process.env.DATABASE_URL });
  let app: Awaited<ReturnType<typeof NestFactory.createApplicationContext>> | null = null;

  try {
    if (!args.dryRun) {
      app = await NestFactory.createApplicationContext(LegacyNotificationBackfillCliModule, {
        logger: ['warn', 'error'],
      });
    }
    const prisma = app?.get(PrismaService);
    const assignments = app?.get(DeviceAssignmentService);
    const probes = app?.get(ProbeResolverService);

    const totals = { read: 0, existing: 0, missing: 0, inserted: 0, failed: 0 };
    const perDay = new Map<string, { read: number; missing: number }>();
    let last: { createAt: Date; id: string } | null = null;

    for (;;) {
      const result: QueryResult<LegacyRow> = await source.query<LegacyRow>(
        legacyNotificationBatchSql(),
        [
          args.from.toISOString(),
          args.to.toISOString(),
          LEGACY_WALL_CLOCK_OFFSET_HOURS,
          last?.createAt ?? null,
          last?.id ?? null,
          BATCH,
        ],
      );
      const rows: LegacyRow[] = result.rows;
      if (rows.length === 0) break;
      last = { createAt: rows[rows.length - 1].createAt, id: rows[rows.length - 1].id };

      const ids = rows.map((r) => r.id);
      const found = await v2.query<{ source_id: string }>(
        'SELECT source_id FROM notifications WHERE source_id = ANY($1::text[])',
        [ids],
      );
      const have = new Set(found.rows.map((r) => r.source_id));
      const missing = rows.filter((r) => !have.has(r.id));
      totals.read += rows.length;
      totals.existing += rows.length - missing.length;
      totals.missing += missing.length;
      for (const r of rows) {
        const day = new Date(r.createAt.getTime() - LEGACY_WALL_CLOCK_OFFSET_HOURS * 3600e3)
          .toISOString()
          .slice(0, 10);
        const d = perDay.get(day) ?? { read: 0, missing: 0 };
        d.read += 1;
        if (!have.has(r.id)) d.missing += 1;
        perDay.set(day, d);
      }

      if (!args.dryRun && prisma && assignments && probes) {
        for (let i = 0; i < missing.length; i += args.concurrency) {
          const results = await Promise.allSettled(
            missing.slice(i, i + args.concurrency).map(async (row) => {
              const { sourceId, createAt, ...dto } = await validatePayload(
                LegacyNotificationDto,
                legacyNotificationRowToPayload(row),
              );
              const channel = dto.probe?.trim() || deriveProbeChannel(dto.message) || null;
              const deviceId = await assignments.resolveDeviceId(dto.serial);
              const probeId =
                deviceId && channel ? await probes.resolveProbeId(deviceId, channel) : null;
              const { category, severity } = classifyNotification(dto.message);
              try {
                await prisma.notifications.create({
                  data: {
                    serial: dto.serial,
                    deviceId,
                    probeId,
                    probe: channel,
                    message: dto.message,
                    detail: dto.detail ?? '',
                    category,
                    severity,
                    sourceId,
                    createAt: createAt ? new Date(createAt) : undefined,
                  },
                });
              } catch (err) {
                // เติมซ้ำ (รันซ้อน/รันซ้ำ) — ถือว่ามีแล้ว
                if (!(
                  err instanceof Prisma.PrismaClientKnownRequestError && err.code === 'P2002'
                )) {
                  throw err;
                }
              }
            }),
          );
          for (const [index, r] of results.entries()) {
            if (r.status === 'fulfilled') totals.inserted += 1;
            else {
              totals.failed += 1;
              if (totals.failed <= 20) {
                logger.warn(`${missing[i + index].id}: ${(r.reason as Error).message}`);
              }
            }
          }
        }
      }
      if (rows.length < BATCH) break;
    }

    for (const [day, d] of [...perDay.entries()].sort()) {
      logger.log(`${day}: ระบบเดิม ${d.read}, v2 ยังไม่มี ${d.missing}`);
    }
    logger.log(
      `${args.from.toISOString()} .. ${args.to.toISOString()}: อ่าน ${totals.read}, มีใน v2 แล้ว ${totals.existing}, ` +
        `ยังไม่มี ${totals.missing}` +
        (args.dryRun
          ? ' (dry-run ไม่ได้เขียน)'
          : `, เติม ${totals.inserted}, ผิดพลาด ${totals.failed}`),
    );
    return totals.failed > 0 ? 1 : 0;
  } finally {
    await source.end();
    await v2.end();
    if (app) await app.close();
  }
}

if (require.main === module) {
  main()
    .then((code) => process.exit(code))
    .catch((err) => {
      console.error(err);
      process.exit(1);
    });
}
