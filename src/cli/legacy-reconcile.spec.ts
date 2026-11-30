import { columnList, diffDailyCounts, parseDays, parseUtcTimestamp } from './legacy-reconcile';

describe('legacy-reconcile', () => {
  it('รายงานเฉพาะ serial-day ที่ v2 มีน้อยกว่าระบบเดิม', () => {
    const legacy = [
      { serial: 'SN-1', day: '2026-11-07', count: 288 },
      { serial: 'SN-2', day: '2026-11-07', count: 288 },
      { serial: 'SN-3', day: '2026-11-07', count: 10 },
    ];
    const v2 = [
      { serial: 'SN-1', day: '2026-11-07', count: 288 },
      { serial: 'SN-2', day: '2026-11-07', count: 280 },
      // SN-3 ไม่มีเลย, SN-4 มีเฉพาะใน v2 (ส่งตรงเข้า v2) — ไม่นับเป็น mismatch
      { serial: 'SN-4', day: '2026-11-07', count: 5 },
    ];
    expect(diffDailyCounts(legacy, v2)).toEqual([
      { serial: 'SN-2', day: '2026-11-07', legacy: 288, v2: 280 },
      { serial: 'SN-3', day: '2026-11-07', legacy: 10, v2: 0 },
    ]);
  });

  it('parseDays: default 1 และตรวจช่วง', () => {
    expect(parseDays([])).toBe(1);
    expect(parseDays(['--days=7'])).toBe(7);
    expect(parseDays(['--days=0'])).toEqual({ error: expect.any(String) });
    expect(parseDays(['--days=abc'])).toEqual({ error: expect.any(String) });
  });

  it('อ่าน timestamp ที่ไม่มี timezone เป็น UTC ไม่ขึ้นกับเครื่องที่รัน', () => {
    expect(parseUtcTimestamp('2026-11-07 10:20:30.123').toISOString()).toBe(
      '2026-11-07T10:20:30.123Z',
    );
  });

  it('columnList แปลงชื่อ field เป็นคอลัมน์ snake_case ของ v2', () => {
    expect(columnList('t', ['simSP', 'dhcpEth', 'email1', 'muteDoorAlarmDuration'])).toBe(
      't.sim_sp AS "simSP", t.dhcp_eth AS "dhcpEth", t.email1 AS "email1", ' +
        't.mute_door_alarm_duration AS "muteDoorAlarmDuration"',
    );
  });
});
