import { LogDays } from '../generated/prisma/client';

export const MAX_MOBILE_POINTS = 300;

type Reading = Pick<LogDays, 'tempDisplay' | 'humidityDisplay'>;

/**
 * ลดจุดกราฟสำหรับจอมือถือ: ไม่เกิน `limit` จุดส่งตามเดิม เกินนั้นแบ่งเป็นช่วงแล้วเก็บแถว
 * ที่อุณหภูมิ/ความชื้นต่ำสุดและสูงสุดของแต่ละช่วง จึงไม่ average และไม่ทำให้ค่าที่พุ่งเกินเกณฑ์หาย
 * จุดแรกและจุดสุดท้ายคงไว้เสมอ — `points` ต้องเรียงตามเวลามาแล้ว และผลยังเรียงเหมือนเดิม
 */
export function downsample<T extends Reading>(points: T[], limit = MAX_MOBILE_POINTS): T[] {
  if (points.length <= limit) return points;

  // ช่วงละไม่เกิน 4 จุด (min/max ของ 2 ค่า) และเผื่อจุดแรก/สุดท้าย
  const buckets = Math.floor((limit - 2) / 4);
  const size = Math.ceil(points.length / buckets);
  const keep = new Set<number>([0, points.length - 1]);

  for (let from = 0; from < points.length; from += size) {
    const to = Math.min(from + size, points.length);
    for (const field of ['tempDisplay', 'humidityDisplay'] as const) {
      let low = from;
      let high = from;
      for (let i = from + 1; i < to; i++) {
        if (points[i][field] < points[low][field]) low = i;
        if (points[i][field] > points[high][field]) high = i;
      }
      keep.add(low).add(high);
    }
  }

  return [...keep].sort((a, b) => a - b).map((i) => points[i]);
}
