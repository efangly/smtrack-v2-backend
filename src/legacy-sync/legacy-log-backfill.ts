import { LEGACY_WALL_CLOCK_OFFSET_HOURS } from './legacy-time';

/** คอลัมน์ของ "LogDays" ใน DB smtrack-log ของระบบเดิมที่ v2 รับเข้า */
export const LEGACY_LOG_COLUMNS = [
  'serial',
  'temp',
  'tempDisplay',
  'humidity',
  'humidityDisplay',
  'sendTime',
  'plug',
  'door1',
  'door2',
  'door3',
  'internet',
  'probe',
  'battery',
  'tempInternal',
  'extMemory',
] as const;

const DAY_MS = 24 * 60 * 60 * 1000;
const MAX_SPAN_DAYS = 31;

export interface BackfillArgs {
  /** วัน UTC แบบ `YYYY-MM-DD` (รวมวันนี้) */
  from: string;
  /** วัน UTC แบบ `YYYY-MM-DD` (ไม่รวมวันนี้) — ไม่เกินวันนี้ เพราะวันนี้ยังรับข้อมูลสดอยู่ */
  to: string;
  dryRun: boolean;
  concurrency: number;
}

export function parseBackfillArgs(argv: string[], now: Date): BackfillArgs | { error: string } {
  const flag = (name: string) =>
    argv.find((a) => a.startsWith(`--${name}=`))?.slice(name.length + 3);
  const today = now.toISOString().slice(0, 10);
  const from = flag('from');
  const to = flag('to') ?? today;
  const isDay = (v: string | undefined): v is string =>
    !!v && /^\d{4}-\d{2}-\d{2}$/.test(v) && !Number.isNaN(Date.parse(`${v}T00:00:00Z`));
  if (!isDay(from)) return { error: '--from=YYYY-MM-DD is required (UTC day, inclusive)' };
  if (!isDay(to)) return { error: '--to must be YYYY-MM-DD (UTC day, exclusive)' };
  if (to > today) return { error: `--to must not be after today (${today})` };
  if (from >= to) return { error: '--from must be before --to' };
  const span = (Date.parse(`${to}T00:00:00Z`) - Date.parse(`${from}T00:00:00Z`)) / DAY_MS;
  if (span > MAX_SPAN_DAYS) return { error: `range must be at most ${MAX_SPAN_DAYS} days` };
  const concurrency = Number(flag('concurrency') ?? 8);
  if (!Number.isInteger(concurrency) || concurrency < 1 || concurrency > 32) {
    return { error: '--concurrency must be 1..32' };
  }
  return { from, to, dryRun: argv.includes('--dry-run'), concurrency };
}

/**
 * จำนวน log ราย serial ต่อวัน (UTC) ในช่วง [from, to) — กติกาเดียวกับ legacy-reconcile
 * (นับ (channel, เวลา) ที่ไม่ซ้ำ) `$3` = ชั่วโมงที่ค่าในคอลัมน์ล้ำ UTC จริง (ระบบเดิม 7, v2 0)
 * ขอบเขตถูกเลื่อนแทนการแปลงคอลัมน์ใน WHERE เพื่อให้ยังใช้ index ได้
 */
export function rangeCountSql(table: string, serialCol: string, timeCol: string): string {
  const offset = 'make_interval(hours => $3)';
  return `SELECT ${serialCol} AS serial, to_char(${timeCol} - ${offset}, 'YYYY-MM-DD') AS day,
            count(DISTINCT (COALESCE(NULLIF(btrim(probe), ''), '1'), ${timeCol})) AS count
       FROM ${table}
      WHERE ${timeCol} >= $1::timestamp + ${offset}
        AND ${timeCol} <  $2::timestamp + ${offset}
      GROUP BY 1, 2`;
}

/** log ของ serial เดียวใน 1 วัน UTC (`$2` = วัน, `$3` = offset) เรียงตามเวลา */
export function legacyDayRowsSql(): string {
  const cols = LEGACY_LOG_COLUMNS.map((c) => `"${c}"`).join(', ');
  const offset = 'make_interval(hours => $3)';
  return `SELECT ${cols} FROM "LogDays"
           WHERE serial = $1
             AND "sendTime" >= $2::timestamp + ${offset}
             AND "sendTime" <  $2::timestamp + interval '1 day' + ${offset}
           ORDER BY "sendTime"`;
}

/**
 * แถวจาก DB ระบบเดิม → payload เดียวกับทางรับสด
 * `sendTime` ส่งเป็นตัวเลขนาฬิกาไทยทั้งดุ้น (ไม่มี timezone) ให้ DTO แปลงเป็น UTC ด้วย `normalizeToUtcIso`
 * ตัวเดียวกับ live จึงได้เวลาตรงกันทุกมิลลิวินาที และ unique index กันซ้ำได้
 */
export function legacyLogRowToPayload(row: Record<string, unknown>): Record<string, unknown> {
  const payload: Record<string, unknown> = {};
  for (const column of LEGACY_LOG_COLUMNS) {
    const value = row[column];
    if (value === null || value === undefined) continue;
    payload[column] = value instanceof Date ? value.toISOString().replace(/Z$/, '') : value;
  }
  return payload;
}

export const BACKFILL_OFFSET_HOURS = LEGACY_WALL_CLOCK_OFFSET_HOURS;
