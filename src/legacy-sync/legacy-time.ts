import { normalizeToUtcIso } from '../telemetry/dto/create-telemetry.dto';

/**
 * `sendTime`/`createAt` ใน DB log ของระบบเดิมเก็บ "ตัวเลขนาฬิกาไทย" ในคอลัมน์ที่ถูกอ่านเป็น UTC
 * (`dateFormat` ของ insert-log และ insert-notification ใต้ TZ=Asia/Bangkok)
 * ไม่ใช้กับเวลาใน history ของ InfluxDB ซึ่งเป็น UTC จริง ส่วน metadata ใช้กฎนี้เฉพาะ WALL_CLOCK_COLUMNS
 */
export const LEGACY_WALL_CLOCK_OFFSET_HOURS = 7;

/**
 * คอลัมน์ metadata ที่ smtrack-device-service ใส่ค่าด้วย `dateFormat` (ตัวเลขนาฬิกาไทย)
 * `installDate`/`expire` ไม่อยู่ในนี้ เพราะมาจาก `@default(now())` ของ Prisma หรือค่าที่ client ส่งมา (UTC)
 */
export const WALL_CLOCK_COLUMNS = ['createAt', 'updateAt'] as const;

/**
 * ค่าที่อ่านจาก DB log ของระบบเดิม → เวลาจริงแบบ UTC
 * ใช้ฟังก์ชันเดียวกับทางรับ live เพื่อให้แถวที่ย้ายมามีเวลาตรงกันทุกมิลลิวินาที (unique index จึงกันซ้ำได้)
 */
export function legacyWallClockToUtc(value: Date): Date {
  return new Date(normalizeToUtcIso(value.toISOString()) as string);
}
