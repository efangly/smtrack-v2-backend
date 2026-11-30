import { legacyWallClockToUtc, WALL_CLOCK_COLUMNS } from './legacy-time';

/**
 * แถวที่อ่านตรงจาก DB ของ device-service (parse เป็น UTC แล้ว) → เวลาจริง
 *
 * `installDate` และ `expire` ไม่แปลง เพราะมาจาก `@default(now())` ของ Prisma หรือค่าที่ client ส่งมา
 * ซึ่งเป็น UTC อยู่แล้ว
 */
export function readSourceRow<T extends Record<string, unknown>>(row: T): T {
  const out: Record<string, unknown> = { ...row };
  for (const column of WALL_CLOCK_COLUMNS) {
    const value = out[column];
    if (value instanceof Date) out[column] = legacyWallClockToUtc(value);
  }
  return out as T;
}
