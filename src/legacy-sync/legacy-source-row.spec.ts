import { readSourceRow } from './legacy-source-row';

describe('readSourceRow', () => {
  it('ลบ 7 ชั่วโมงเฉพาะ createAt/updateAt ส่วน installDate/expire คงเดิม', () => {
    const at = new Date('2026-11-27T15:33:49.532Z');
    const row = { createAt: at, updateAt: at, installDate: at, expire: at, name: 'x' };

    const out = readSourceRow(row);

    expect(out.createAt.toISOString()).toBe('2026-11-27T08:33:49.532Z');
    expect(out.updateAt.toISOString()).toBe('2026-11-27T08:33:49.532Z');
    expect(out.installDate).toBe(at);
    expect(out.expire).toBe(at);
    expect(row.createAt).toBe(at);
  });

  it('ค่า null ผ่านไปเหมือนเดิม', () => {
    expect(readSourceRow({ createAt: null })).toEqual({ createAt: null });
  });
});
