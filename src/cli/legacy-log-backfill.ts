/**
 * เติม log ย้อนหลังจาก DB smtrack-log ของระบบเดิมเข้า v2 (ใช้เมื่อ v2 รับ log ไม่ครบ เช่น มี consumer ตัวอื่นแย่ง queue)
 *
 *   node dist/cli/legacy-log-backfill --from=2026-12-01 [--to=2026-12-07] [--dry-run] [--concurrency=8]
 *
 * - ช่วงเวลาเป็นวัน UTC `[from, to)` ไม่รวมวันนี้ (ยังรับข้อมูลสดอยู่)
 * - อ่านอย่างเดียวฝั่งระบบเดิม (transaction read-only) เขียนผ่าน `TelemetryService.ingest()` ตัวเดียวกับทางรับสด
 *   จึงใช้กติกาเวลา/จุดติดตั้ง/กันซ้ำ `(serial, probe, sendTime)` เดียวกัน — รันซ้ำได้ปลอดภัย
 * - เติมเฉพาะ (serial, วัน) ที่ v2 มีน้อยกว่าระบบเดิม แล้วนับเทียบอีกครั้งตอนจบ
 * - จุดติดตั้งที่ประทับให้ log คือจุดปัจจุบันของกล่อง (เหมือนทางรับสด) ถ้ากล่องถูกย้ายจุดในช่วงที่เติม
 *   log เก่าจะถูกประทับที่จุดใหม่ — ตรวจก่อนเติมถ้าช่วงนั้นมีการเปลี่ยนกล่อง
 * - ไม่พิมพ์ค่าใน payload ออก log (มีแต่ serial, วัน, จำนวน)
 *
 * env: SOURCE_LOG_DATABASE_URL (smtrack-log), DATABASE_URL (v2)
 * exit code: 0 = ครบ, 1 = ยังขาด/มีแถวที่เติมไม่ได้, 2 = ใช้ผิด
 */
import 'reflect-metadata';
import 'dotenv/config';
import { NestFactory } from '@nestjs/core';
import { Logger } from '@nestjs/common';
import { Pool, types } from 'pg';
import { LegacyLogBackfillCliModule } from './legacy-log-backfill.module';
import { TelemetryService } from '../telemetry/telemetry.service';
import { CreateTelemetryDto } from '../telemetry/dto/create-telemetry.dto';
import { validatePayload } from '../consumer/validate-payload.util';
import { diffDailyCounts, DailyCount, parseUtcTimestamp } from './legacy-reconcile';
import {
  BACKFILL_OFFSET_HOURS,
  legacyDayRowsSql,
  legacyLogRowToPayload,
  parseBackfillArgs,
  rangeCountSql,
} from '../legacy-sync/legacy-log-backfill';

async function counts(
  pool: Pool,
  sql: string,
  from: string,
  to: string,
  offset: number,
): Promise<DailyCount[]> {
  const { rows } = await pool.query<{ serial: string; day: string; count: string }>(sql, [
    from,
    to,
    offset,
  ]);
  return rows.map((r) => ({ serial: r.serial, day: r.day, count: Number(r.count) }));
}

async function main(): Promise<number> {
  const logger = new Logger('LegacyLogBackfill');
  const args = parseBackfillArgs(process.argv.slice(2), new Date());
  if ('error' in args) {
    console.error(args.error);
    return 2;
  }
  const sourceUrl = process.env.SOURCE_LOG_DATABASE_URL;
  if (!sourceUrl || !process.env.DATABASE_URL) {
    console.error('SOURCE_LOG_DATABASE_URL and DATABASE_URL are required');
    return 2;
  }

  types.setTypeParser(types.builtins.TIMESTAMP, parseUtcTimestamp);
  const source = new Pool({
    connectionString: sourceUrl,
    options: '-c default_transaction_read_only=on',
  });
  const v2 = new Pool({ connectionString: process.env.DATABASE_URL });
  const legacySql = rangeCountSql('"LogDays"', '"serial"', '"sendTime"');
  const v2Sql = rangeCountSql('log_days_all', 'serial', 'send_time');
  const measure = async () =>
    diffDailyCounts(
      await counts(source, legacySql, args.from, args.to, BACKFILL_OFFSET_HOURS),
      await counts(v2, v2Sql, args.from, args.to, 0),
    );

  let app: Awaited<ReturnType<typeof NestFactory.createApplicationContext>> | null = null;
  try {
    const before = await measure();
    const missing = before.reduce((sum, m) => sum + (m.legacy - m.v2), 0);
    logger.log(
      `${args.from} .. ${args.to}: ${before.length} serial-day(s) ที่ v2 น้อยกว่า, ขาดรวม ${missing} แถว (ไม่ซ้ำ)`,
    );
    if (args.dryRun || before.length === 0) return before.length === 0 ? 0 : 1;

    app = await NestFactory.createApplicationContext(LegacyLogBackfillCliModule, {
      logger: ['warn', 'error'],
    });
    const telemetry = app.get(TelemetryService);
    let processed = 0;
    let failed = 0;

    for (const m of before) {
      const { rows } = await source.query(legacyDayRowsSql(), [
        m.serial,
        m.day,
        BACKFILL_OFFSET_HOURS,
      ]);
      for (let i = 0; i < rows.length; i += args.concurrency) {
        const results = await Promise.allSettled(
          rows.slice(i, i + args.concurrency).map(async (row) => {
            const dto = await validatePayload(
              CreateTelemetryDto,
              legacyLogRowToPayload(row as Record<string, unknown>),
            );
            await telemetry.ingest(dto);
          }),
        );
        for (const r of results) {
          if (r.status === 'fulfilled') processed += 1;
          else {
            failed += 1;
            if (failed <= 20) logger.warn(`${m.serial} ${m.day}: ${(r.reason as Error).message}`);
          }
        }
      }
      logger.log(`${m.serial} ${m.day}: อ่าน ${rows.length} แถว`);
    }

    const after = await measure();
    const left = after.reduce((sum, m) => sum + (m.legacy - m.v2), 0);
    logger.log(
      `ส่งเข้า ingest ${processed} แถว, ผิดพลาด ${failed}; หลังเติมยังขาด ${left} แถว ใน ${after.length} serial-day(s)`,
    );
    return failed > 0 || after.length > 0 ? 1 : 0;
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
