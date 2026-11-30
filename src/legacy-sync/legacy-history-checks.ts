/**
 * ตรวจความเสียหายของประวัติใน v2 ที่การเทียบ metadata มองไม่เห็น (ADR-0008)
 * ตรวจเฉพาะตารางหลัก (`log_days`, `notifications`) ไม่รวมข้อมูลที่ archive ไปแล้ว และ scan ทั้งตาราง
 */

export interface HistoryProblem {
  check: string;
  severity: 'error' | 'warn';
  sql: string;
}

/**
 * ตอน ingest v2 สร้าง probe ให้ทุก channel ที่ยังไม่มี (ProbeResolverService) แถวที่มี device_id และ
 * channel แต่ probe_id เป็น NULL จึงแปลว่า probe ถูกลบทีหลัง
 * - จุดนั้นมี probe ช่องเดิมอยู่ (error): ประวัติหลุดจาก probe ที่ยังใช้งาน
 * - ไม่มีแล้ว (warn): อาจเป็นการลบ probe ตามปกติ
 */
const orphanedProbe = (table: string, probeExists: boolean) => `
  SELECT d.static_name AS site, h.probe AS channel, count(*)::int AS rows,
         min(h.create_at) AS first, max(h.create_at) AS last
    FROM ${table} h
    JOIN devices d ON d.id = h.device_id
   WHERE h.probe_id IS NULL AND h.probe IS NOT NULL
     AND ${probeExists ? '' : 'NOT '}EXISTS (
       SELECT 1 FROM probes p WHERE p.device_id = h.device_id AND p.channel = h.probe)
   GROUP BY 1, 2 ORDER BY 1, 2`;

/**
 * log ถูกประทับจุดติดตั้งตามที่ v2 รู้ ณ ตอนรับ ถ้ารับหลังกล่องถูกถอดจากจุดนั้นแล้ว (sync ช้ากว่าการ
 * เปลี่ยนกล่อง) หรือกล่องไม่เคยอยู่จุดนั้นเลย แถวนั้นอยู่ผิดจุด
 * เผื่อ 1 นาทีให้นาฬิกาของสองระบบ และไม่ตรวจ startedAt เพราะบางค่ามาจากคอลัมน์เวลาของระบบเดิม
 */
const misplacedLog = `
  SELECT d.static_name AS site, l.serial AS channel, count(*)::int AS rows,
         min(l.create_at) AS first, max(l.create_at) AS last
    FROM log_days l
    JOIN devices d ON d.id = l.device_id
   WHERE NOT EXISTS (
       SELECT 1 FROM device_assignments a
        WHERE a.device_id = l.device_id AND a.serial = l.serial
          AND (a.ended_at IS NULL OR l.create_at <= a.ended_at + interval '1 minute'))
   GROUP BY 1, 2 ORDER BY 1, 2`;

export const HISTORY_CHECKS: HistoryProblem[] = [
  {
    check: 'log หลุดจาก probe ที่ยังมีอยู่ (channel)',
    severity: 'error',
    sql: orphanedProbe('log_days', true),
  },
  {
    check: 'notification หลุดจาก probe ที่ยังมีอยู่ (channel)',
    severity: 'error',
    sql: orphanedProbe('notifications', true),
  },
  {
    check: 'log ไม่มี probe และจุดนั้นไม่มีช่องนี้แล้ว (channel)',
    severity: 'warn',
    sql: orphanedProbe('log_days', false),
  },
  {
    check: 'notification ไม่มี probe และจุดนั้นไม่มีช่องนี้แล้ว (channel)',
    severity: 'warn',
    sql: orphanedProbe('notifications', false),
  },
  { check: 'log อยู่ผิดจุดติดตั้ง (serial)', severity: 'error', sql: misplacedLog },
];

export interface HistoryRow {
  site: string;
  channel: string;
  rows: number;
  first: Date;
  last: Date;
}

export function formatHistoryRow(problem: HistoryProblem, row: HistoryRow): string {
  return (
    `[history:${problem.severity}] ${problem.check}: ${row.site} / ${row.channel} ` +
    `${row.rows} แถว (${row.first.toISOString()} ถึง ${row.last.toISOString()})`
  );
}
