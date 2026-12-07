const DAY_MS = 24 * 60 * 60 * 1000;
const MAX_SPAN_DAYS = 31;

export interface NotificationBackfillArgs {
  /** เวลา UTC (รวม) */
  from: Date;
  /** เวลา UTC (ไม่รวม) — ค่าเริ่มต้นคือตอนที่เริ่มรัน */
  to: Date;
  dryRun: boolean;
  concurrency: number;
}

export function parseNotificationBackfillArgs(
  argv: string[],
  now: Date,
): NotificationBackfillArgs | { error: string } {
  const flag = (name: string) =>
    argv.find((a) => a.startsWith(`--${name}=`))?.slice(name.length + 3);
  const parse = (value: string | undefined): Date | null => {
    if (!value || !/^\d{4}-\d{2}-\d{2}(T\d{2}:\d{2}(:\d{2}(\.\d+)?)?Z)?$/.test(value)) return null;
    const date = new Date(value.length === 10 ? `${value}T00:00:00Z` : value);
    return Number.isNaN(date.getTime()) ? null : date;
  };
  const from = parse(flag('from'));
  if (!from) return { error: '--from=YYYY-MM-DD or YYYY-MM-DDTHH:mm:ssZ is required (UTC)' };
  const toFlag = flag('to');
  const to = toFlag === undefined ? now : parse(toFlag);
  if (!to) return { error: '--to must be YYYY-MM-DD or YYYY-MM-DDTHH:mm:ssZ (UTC)' };
  if (to > now) return { error: '--to must not be in the future' };
  if (from >= to) return { error: '--from must be before --to' };
  if ((to.getTime() - from.getTime()) / DAY_MS > MAX_SPAN_DAYS) {
    return { error: `range must be at most ${MAX_SPAN_DAYS} days` };
  }
  const concurrency = Number(flag('concurrency') ?? 8);
  if (!Number.isInteger(concurrency) || concurrency < 1 || concurrency > 32) {
    return { error: '--concurrency must be 1..32' };
  }
  return { from, to, dryRun: argv.includes('--dry-run'), concurrency };
}

/**
 * อ่านแจ้งเตือนของระบบเดิมในช่วง [$1, $2) หลังเลื่อนเป็นเวลาไทย (`$3` ชั่วโมง) เรียงตามเวลา
 * keyset ด้วย (createAt, id) เพื่ออ่านเป็นชุดโดยไม่ใช้ OFFSET: `$4`/`$5` คือค่าสุดท้ายของชุดก่อน
 */
export function legacyNotificationBatchSql(): string {
  const offset = 'make_interval(hours => $3)';
  return `SELECT id, serial, message, detail, "createAt" FROM "Notifications"
           WHERE "createAt" >= $1::timestamp + ${offset}
             AND "createAt" <  $2::timestamp + ${offset}
             AND ($4::timestamp IS NULL OR ("createAt", id) > ($4::timestamp, $5::text))
           ORDER BY "createAt", id
           LIMIT $6`;
}

/**
 * แถวของระบบเดิม → payload เดียวกับที่ `smtrack-insert-notification` ส่งมาทางสด
 * (`sourceId` = id เดิม, `createAt` เป็นตัวเลขนาฬิกาไทยทั้งดุ้นไม่มี timezone ให้ DTO แปลงด้วยกฎเดียวกับ live)
 */
export function legacyNotificationRowToPayload(row: {
  id: string;
  serial: string;
  message: string;
  detail: string | null;
  createAt: Date;
}): Record<string, unknown> {
  return {
    sourceId: row.id,
    serial: row.serial,
    message: row.message,
    detail: row.detail ?? '',
    createAt: row.createAt.toISOString().replace(/Z$/, ''),
  };
}
