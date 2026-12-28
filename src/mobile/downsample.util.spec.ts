import { downsample } from './downsample.util';

const series = (n: number) =>
  Array.from({ length: n }, (_, i) => ({ i, tempDisplay: 5, humidityDisplay: 50 }));

describe('downsample', () => {
  it('ไม่เกิน limit คืนชุดเดิม', () => {
    const points = series(300);
    expect(downsample(points)).toBe(points);
  });

  it('เกิน limit: ไม่เกิน 300 จุด เรียงตามเดิม และคงจุดแรก/สุดท้าย', () => {
    const out = downsample(series(1812));
    const order = out.map((p) => p.i);
    expect(out.length).toBeLessThanOrEqual(300);
    expect(order).toEqual([...order].sort((a, b) => a - b));
    expect(order[0]).toBe(0);
    expect(order.at(-1)).toBe(1811);
  });

  it('ค่าพุ่ง/ตกของทั้งอุณหภูมิและความชื้นไม่หาย', () => {
    const points = series(1812);
    points[401].tempDisplay = 40;
    points[902].tempDisplay = -20;
    points[1203].humidityDisplay = 99;
    points[1504].humidityDisplay = 1;

    const kept = downsample(points).map((p) => p.i);
    expect(kept).toEqual(expect.arrayContaining([401, 902, 1203, 1504]));
  });
});
