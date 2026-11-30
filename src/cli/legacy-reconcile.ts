/**
 * Legacy sync — reconciliation รายวัน (ADR-0007/0008, docs/legacy-sync-contract.md §6)
 *
 *   node dist/cli/legacy-reconcile [--days=1] [--skip-logs]
 *
 * อ่านอย่างเดียวทั้งสองฝั่ง:
 * 1. metadata: เทียบ "เนื้อหา" กับ DB ของ device-service (ไม่เทียบ updateAt เพราะ relay ใช้เวลาของ outbox)
 * 2. ประวัติใน v2: log/notification ที่หลุดจาก probe หรืออยู่ผิดจุดติดตั้ง ซึ่งข้อ 1 มองไม่เห็น
 * 3. จำนวน log ราย serial ต่อวัน (UTC) ย้อนหลัง N วันที่จบแล้ว — ไม่นับวันนี้ที่ยังรับข้อมูลอยู่
 *    แปลงเวลาไทยของระบบเดิมเป็น UTC ก่อนจัดวัน และไม่นับแถวซ้ำ
 *
 * env: SOURCE_DATABASE_URL (smtrack-device), SOURCE_LOG_DATABASE_URL (smtrack-log — LogDays ใน DB ของ
 * device-service เป็นแค่ cache ชั่วคราว ใช้นับแทนไม่ได้), DATABASE_URL (v2)
 * exit code: 0 = ไม่มี error (อาจมี warn), 1 = พบ error (CronJob เป็น Failed → alert), 2 = ใช้ผิด
 *
 * ระบบเดิมยังทำงานอยู่ ความต่างของข้อมูลที่เพิ่งเปลี่ยนจึงอาจเป็นแค่ sync ยังไปไม่ถึง ให้รันซ้ำก่อนสรุป
 */
import 'dotenv/config';
import { Pool, PoolClient, types } from 'pg';
import { LEGACY_WALL_CLOCK_OFFSET_HOURS } from '../legacy-sync/legacy-time';
import {
  diffMetadata,
  LegacyMetadata,
  Row,
  V2_FIELDS,
  V2Metadata,
} from '../legacy-sync/legacy-metadata-diff';
import { formatHistoryRow, HISTORY_CHECKS, HistoryRow } from '../legacy-sync/legacy-history-checks';

/** จำนวนบรรทัดสูงสุดต่อกลุ่ม กัน log ของ CronJob ท่วมตอนข้อมูลต่างกันทั้งชุด */
const MAX_LINES = 50;

export interface DailyCount {
  serial: string;
  day: string;
  count: number;
}

export interface LogMismatch {
  serial: string;
  day: string;
  legacy: number;
  v2: number;
}

/** v2 มีมากกว่าได้ (กล่องส่งเข้า v2 ตรงหลังย้าย) — mismatch คือ v2 มีน้อยกว่าระบบเดิมเท่านั้น */
export function diffDailyCounts(legacy: DailyCount[], v2: DailyCount[]): LogMismatch[] {
  const key = (c: { serial: string; day: string }) => `${c.serial}|${c.day}`;
  const v2Counts = new Map(v2.map((c) => [key(c), c.count]));
  return legacy
    .map((c) => ({ serial: c.serial, day: c.day, legacy: c.count, v2: v2Counts.get(key(c)) ?? 0 }))
    .filter((m) => m.v2 < m.legacy);
}

/**
 * `timestamp without time zone` ของทั้งสอง DB คือ UTC ตามที่ Prisma อ่าน — pg แปลงเป็นเวลาของเครื่อง
 * เป็นค่า default ซึ่งทำให้ผลขึ้นกับ timezone ของเครื่องที่รัน
 */
export function parseUtcTimestamp(value: string): Date {
  return new Date(`${value.replace(' ', 'T')}Z`);
}

const snakeCase = (field: string) => field.replace(/([a-z0-9])([A-Z])/g, '$1_$2').toLowerCase();

export function columnList(alias: string, fields: string[]): string {
  return fields.map((f) => `${alias}.${snakeCase(f)} AS "${f}"`).join(', ');
}

/** อ่านทุกตารางจาก snapshot เดียวกัน ไม่ให้การเขียนระหว่างอ่านทำให้ตารางขัดกันเอง */
async function readSnapshot<T>(pool: Pool, read: (client: PoolClient) => Promise<T>): Promise<T> {
  const client = await pool.connect();
  try {
    await client.query('BEGIN TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY');
    return await read(client);
  } finally {
    await client.query('ROLLBACK').catch(() => undefined);
    client.release();
  }
}

const select = async (client: PoolClient, sql: string): Promise<Row[]> =>
  (await client.query<Row>(sql)).rows;

async function readLegacyMetadata(c: PoolClient): Promise<LegacyMetadata> {
  const bySerial = (table: string) =>
    `SELECT t.*, d."staticName" AS "siteName" FROM "${table}" t JOIN "Devices" d ON d.id = t.sn
      ORDER BY t."createAt", t.id`;
  const bySite = (table: string) =>
    `SELECT t.*, d.id AS "boxSerial" FROM "${table}" t
       JOIN "Devices" d ON d."staticName" = t."devName" ORDER BY t."createAt", t.id`;
  return {
    devices: await select(c, 'SELECT * FROM "Devices" ORDER BY seq'),
    probes: await select(c, bySerial('Probes')),
    configs: await select(c, bySerial('Configs')),
    repairs: await select(c, bySite('Repairs')),
    warranties: await select(c, bySite('Warranties')),
  };
}

async function readV2Metadata(c: PoolClient): Promise<V2Metadata> {
  const onSite = (table: string, fields: string[]) =>
    `SELECT t.id, d.static_name AS "siteName", ${columnList('t', fields)}
       FROM ${table} t JOIN devices d ON d.id = t.device_id`;
  const onBox = (table: string, fields: string[]) =>
    `SELECT t.id, t.serial, ${columnList('t', fields)} FROM ${table} t`;
  const claims = await select(
    c,
    `SELECT entity, legacy_id AS "legacyId", target_id AS "targetId"
       FROM legacy_sync_map WHERE NOT retired`,
  );
  return {
    devices: await select(
      c,
      `SELECT d.id, d.serial, d.online, ${columnList('d', V2_FIELDS.site)},
              ${columnList('h', V2_FIELDS.hardware)}
         FROM devices d LEFT JOIN hardware h ON h.serial = d.serial`,
    ),
    probes: await select(c, onSite('probes', V2_FIELDS.probe)),
    configs: await select(c, onSite('configs', V2_FIELDS.config)),
    repairs: await select(c, onBox('repairs', [...V2_FIELDS.repair, 'seq'])),
    warranties: await select(c, onBox('warranties', V2_FIELDS.warranty)),
    claims: claims as V2Metadata['claims'],
  };
}

function printLimited(lines: string[], print: (line: string) => void): void {
  lines.slice(0, MAX_LINES).forEach((line) => print(line));
  if (lines.length > MAX_LINES) print(`… อีก ${lines.length - MAX_LINES} รายการ`);
}

export function parseDays(argv: string[]): number | { error: string } {
  const flag = argv.find((a) => a.startsWith('--days='));
  if (!flag) return 1;
  const days = Number(flag.slice('--days='.length));
  if (!Number.isInteger(days) || days < 1 || days > 31) return { error: '--days must be 1..31' };
  return days;
}

/**
 * จำนวน log ราย serial ต่อวัน (UTC) ของ N วันที่จบแล้ว
 *
 * - `offsetHours` คือจำนวนชั่วโมงที่ค่าในคอลัมน์เวลาล้ำ UTC จริง (ระบบเดิม = เวลาไทย) ขอบเขตถูกเลื่อน
 *   แทนการแปลงคอลัมน์ใน WHERE เพื่อให้ยังใช้ index ได้
 * - นับ (channel, เวลา) ที่ไม่ซ้ำ และจัด channel แบบเดียวกับ ingest เพราะ v2 เก็บแถวซ้ำได้แถวเดียว
 */
export function dailyCountSql(table: string, serialCol: string, timeCol: string): string {
  const offset = 'make_interval(hours => $2)';
  const today = "date_trunc('day', now() AT TIME ZONE 'UTC')";
  return `SELECT ${serialCol} AS serial, to_char(${timeCol} - ${offset}, 'YYYY-MM-DD') AS day,
            count(DISTINCT (COALESCE(NULLIF(btrim(probe), ''), '1'), ${timeCol})) AS count
       FROM ${table}
      WHERE ${timeCol} >= ${today} - make_interval(days => $1) + ${offset}
        AND ${timeCol} <  ${today} + ${offset}
      GROUP BY 1, 2`;
}

async function dailyCounts(
  pool: Pool,
  sql: string,
  days: number,
  offsetHours: number,
): Promise<DailyCount[]> {
  const { rows } = await pool.query<{ serial: string; day: string; count: string }>(sql, [
    days,
    offsetHours,
  ]);
  return rows.map((r) => ({ serial: r.serial, day: r.day, count: Number(r.count) }));
}

async function main(): Promise<number> {
  const argv = process.argv.slice(2);
  const days = parseDays(argv);
  if (typeof days !== 'number') {
    console.error(days.error);
    return 2;
  }
  const skipLogs = argv.includes('--skip-logs');
  const sourceUrl = process.env.SOURCE_DATABASE_URL;
  const sourceLogUrl = process.env.SOURCE_LOG_DATABASE_URL;
  if (!sourceUrl || !process.env.DATABASE_URL) {
    console.error('SOURCE_DATABASE_URL and DATABASE_URL are required');
    return 2;
  }
  if (!sourceLogUrl && !skipLogs) {
    console.error('SOURCE_LOG_DATABASE_URL is required (หรือระบุ --skip-logs)');
    return 2;
  }

  types.setTypeParser(types.builtins.TIMESTAMP, parseUtcTimestamp);
  const legacy = new Pool({ connectionString: sourceUrl });
  const legacyLog = skipLogs ? null : new Pool({ connectionString: sourceLogUrl });
  const v2 = new Pool({ connectionString: process.env.DATABASE_URL });
  let errors = 0;
  let warnings = 0;

  try {
    const findings = diffMetadata(
      await readSnapshot(legacy, readLegacyMetadata),
      await readSnapshot(v2, readV2Metadata),
    );
    for (const severity of ['error', 'warn'] as const) {
      const lines = findings
        .filter((f) => f.severity === severity)
        .map((f) => `[${f.entity}:${severity}] ${f.key}: ${f.message}`);
      printLimited(lines, (line) => console.error(line));
      if (severity === 'error') errors += lines.length;
      else warnings += lines.length;
    }
    console.log(`[metadata] ${findings.filter((f) => f.severity === 'error').length} error(s)`);

    for (const problem of HISTORY_CHECKS) {
      const { rows } = await v2.query<HistoryRow>(problem.sql);
      printLimited(
        rows.map((row) => formatHistoryRow(problem, row)),
        (line) => console.error(line),
      );
      if (problem.severity === 'error') errors += rows.length;
      else warnings += rows.length;
      console.log(`[history] ${problem.check}: ${rows.length} กลุ่ม`);
    }

    if (legacyLog) {
      const logMismatches = diffDailyCounts(
        await dailyCounts(
          legacyLog,
          dailyCountSql('"LogDays"', '"serial"', '"sendTime"'),
          days,
          LEGACY_WALL_CLOCK_OFFSET_HOURS,
        ),
        await dailyCounts(v2, dailyCountSql('log_days_all', 'serial', 'send_time'), days, 0),
      );
      printLimited(
        logMismatches.map((m) => `[log:error] ${m.serial} ${m.day}: legacy=${m.legacy} v2=${m.v2}`),
        (line) => console.error(line),
      );
      errors += logMismatches.length;
      console.log(`[log] ${days} day(s): ${logMismatches.length} serial-day mismatch(es)`);
    } else {
      console.log('[log] ข้ามการนับ log (--skip-logs) — ยังใช้เป็นเกณฑ์ cutover ไม่ได้');
    }
  } finally {
    await Promise.all([legacy.end(), legacyLog?.end(), v2.end()]);
  }

  console.log(
    errors === 0
      ? `reconciliation OK (${warnings} warning(s))`
      : `reconciliation FAILED: ${errors} error(s), ${warnings} warning(s)`,
  );
  return errors === 0 ? 0 : 1;
}

if (require.main === module) {
  main()
    .then((code) => process.exit(code))
    .catch((err) => {
      console.error(err);
      process.exit(1);
    });
}
