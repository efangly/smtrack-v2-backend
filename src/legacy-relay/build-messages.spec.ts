import { validatePayload } from '../consumer/validate-payload.util';
import { LegacyDeviceSwappedDto } from '../legacy-sync/dto/legacy-snapshot.dto';
import { buildMessages, OutboxRow } from './build-messages';
import { relayNextTransaction } from './relay';

const at = (ms: number) => new Date(Date.UTC(2026, 0, 1, 0, 0, 0, ms));
let id = 0;

const row = (over: Partial<OutboxRow>): OutboxRow => ({
  id: String(++id),
  entity: 'device',
  op: 'UPDATE',
  pk: 'L-A',
  old_row: null,
  new_row: null,
  occurred_at: at(id),
  ...over,
});

const deviceRow = (deviceId: string, serial: string, staticName: string) => ({
  deviceId,
  id: serial,
  staticName,
  hospital: 'TEN-1',
  ward: 'DEP-1',
  status: true,
  seq: 1,
  firmware: '1.0.0',
  online: false,
  installDate: '2025-01-01T08:00:00',
  createAt: '2025-01-01T08:00:00.123',
  updateAt: '2025-01-02T08:00:00',
});

describe('buildMessages', () => {
  it('ใช้เวลาจาก outbox เป็น updateAt และใส่ timezone ตามที่มาของแต่ละคอลัมน์', () => {
    const [message] = buildMessages([
      row({ op: 'INSERT', new_row: deviceRow('L-A', 'SN-A', 'SITE-1'), occurred_at: at(5) }),
    ]);

    expect(message).toMatchObject({
      pattern: 'legacy.device.upserted',
      data: {
        updateAt: at(5).toISOString(),
        // createAt เป็นนาฬิกาไทย ส่วน installDate เป็น UTC อยู่แล้ว
        createAt: '2025-01-01T08:00:00.123+07:00',
        installDate: '2025-01-01T08:00:00Z',
      },
    });
  });

  it('ไม่แตะ Warranties.installDate ซึ่งเป็นข้อความอิสระ', () => {
    const [message] = buildMessages([
      row({
        entity: 'warranty',
        op: 'INSERT',
        pk: 'W1',
        new_row: { id: 'W1', installDate: '2025-01-01T08:00:00', expire: '2027-01-01T00:00:00' },
      }),
    ]);

    expect(message.data).toMatchObject({
      installDate: '2025-01-01T08:00:00',
      expire: '2027-01-01T00:00:00Z',
    });
  });

  it('ลบ: device ส่ง deviceId + serial ส่วน entity อื่นส่ง PK', () => {
    const messages = buildMessages([
      row({ op: 'DELETE', pk: 'L-A', old_row: deviceRow('L-A', 'SN-A', 'S'), occurred_at: at(1) }),
      row({ entity: 'probe', op: 'DELETE', pk: 'P1', old_row: { id: 'P1' }, occurred_at: at(2) }),
    ]);

    expect(messages).toEqual([
      {
        pattern: 'legacy.device.deleted',
        data: { deviceId: 'L-A', id: 'SN-A', updateAt: at(1).toISOString() },
      },
      { pattern: 'legacy.probe.deleted', data: { id: 'P1', updateAt: at(2).toISOString() } },
    ]);
  });

  it('changeDevice: รวมสองแถวเป็น legacy.device.swapped และส่งก่อน event อื่นของ transaction', async () => {
    const messages = buildMessages([
      row({
        pk: 'L-A',
        old_row: deviceRow('L-A', 'SN-A', 'SITE-1'),
        new_row: deviceRow('L-A', 'SN-A', 'RANDOM'),
        occurred_at: at(1),
      }),
      row({
        entity: 'config',
        pk: 'CA',
        new_row: { id: 'CA', sn: 'SN-A' },
        occurred_at: at(2),
      }),
      row({ entity: 'probe', op: 'DELETE', pk: 'PA', old_row: { id: 'PA' }, occurred_at: at(3) }),
      row({
        pk: 'L-B',
        old_row: deviceRow('L-B', 'SN-B', 'SPARE'),
        new_row: deviceRow('L-B', 'SN-B', 'SITE-1'),
        occurred_at: at(4),
      }),
    ]);

    expect(messages.map((m) => m.pattern)).toEqual([
      'legacy.device.swapped',
      'legacy.config.upserted',
      'legacy.probe.deleted',
    ]);
    expect(messages[0].data).toMatchObject({
      staticName: 'SITE-1',
      removed: { deviceId: 'L-A', staticName: 'RANDOM', updateAt: at(4).toISOString() },
      installed: { deviceId: 'L-B', staticName: 'SITE-1' },
      updateAt: at(4).toISOString(),
    });
    // ฝั่ง v2 ต้อง validate ผ่าน
    await expect(validatePayload(LegacyDeviceSwappedDto, messages[0].data)).resolves.toBeDefined();
  });

  it('สลับชื่อกันสองทางได้ swap เดียว', () => {
    const messages = buildMessages([
      row({
        pk: 'L-A',
        old_row: deviceRow('L-A', 'SN-A', 'ONE'),
        new_row: deviceRow('L-A', 'SN-A', 'TWO'),
      }),
      row({
        pk: 'L-B',
        old_row: deviceRow('L-B', 'SN-B', 'TWO'),
        new_row: deviceRow('L-B', 'SN-B', 'ONE'),
      }),
    ]);

    expect(messages.map((m) => m.pattern)).toEqual(['legacy.device.swapped']);
  });

  it('แก้ชื่อจุดติดตั้งแถวเดียวเป็น upsert ธรรมดา', () => {
    const messages = buildMessages([
      row({
        old_row: deviceRow('L-A', 'SN-A', 'OLD-NAME'),
        new_row: deviceRow('L-A', 'SN-A', 'NEW-NAME'),
      }),
    ]);

    expect(messages.map((m) => m.pattern)).toEqual(['legacy.device.upserted']);
  });

  it('ยุบหลาย event ของแถวเดียวกันใน transaction โดยคงลำดับที่เจอครั้งแรก', () => {
    const messages = buildMessages([
      row({ entity: 'device', op: 'INSERT', pk: 'L-A', new_row: { seq: 1 } }),
      row({ entity: 'probe', op: 'INSERT', pk: 'P1', new_row: { id: 'P1' } }),
      row({ entity: 'device', op: 'UPDATE', pk: 'L-A', new_row: { seq: 2 } }),
    ]);

    expect(messages.map((m) => [m.pattern, m.data.seq ?? m.data.id])).toEqual([
      ['legacy.device.upserted', 2],
      ['legacy.probe.upserted', 'P1'],
    ]);
  });
});

describe('relayNextTransaction', () => {
  const rows = () => [
    row({ id: '10', entity: 'probe', op: 'DELETE', pk: 'P1', old_row: { id: 'P1' } }),
  ];

  it('ลบแถวหลัง publish สำเร็จเท่านั้น และลบเฉพาะ id ที่อ่านมา', async () => {
    const calls: string[] = [];
    const db = {
      query: jest.fn(async (sql: string, params?: unknown[]) => {
        calls.push(sql.startsWith('DELETE') ? `delete ${String(params?.[0])}` : 'select');
        return { rows: sql.startsWith('DELETE') ? [] : rows() };
      }),
    };
    const publisher = { publish: jest.fn(async () => void calls.push('publish')) };

    await expect(relayNextTransaction(db, publisher)).resolves.toBe(1);
    expect(calls).toEqual(['select', 'publish', 'delete 10']);
  });

  it('publish ไม่สำเร็จ: ไม่ลบ', async () => {
    const db = { query: jest.fn().mockResolvedValue({ rows: rows() }) };
    const publisher = { publish: jest.fn().mockRejectedValue(new Error('unroutable')) };

    await expect(relayNextTransaction(db, publisher)).rejects.toThrow('unroutable');
    expect(db.query).toHaveBeenCalledTimes(1);
  });

  it('outbox ว่าง: ไม่ publish', async () => {
    const db = { query: jest.fn().mockResolvedValue({ rows: [] }) };
    const publisher = { publish: jest.fn() };

    await expect(relayNextTransaction(db, publisher)).resolves.toBe(0);
    expect(publisher.publish).not.toHaveBeenCalled();
  });
});
