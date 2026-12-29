import { connectAsync, MqttClient } from 'mqtt';
import request from 'supertest';
import { API_PREFIX, BASE_URL, createDb, Db, waitFor, sleep } from './utils/harness';
import { bearerUser } from './utils/auth';

const SERIAL = 'E2E-DIAG-BOX';

/** ส่งผ่าน broker จริง (MQTT_BROKER_URL) เพื่อพิสูจน์ทั้ง topic matching และ shared subscription */
describe('Device diagnostics (e2e)', () => {
  let prisma: Db;
  let device: MqttClient;

  // ลบ hardware แล้ว event/health ตามไปด้วย (onDelete: Cascade)
  const cleanup = () => prisma.hardware.deleteMany({ where: { serial: SERIAL } });

  const publish = (kind: 'event' | 'health', payload: object) =>
    device.publishAsync(`devices/${SERIAL}/${kind}`, JSON.stringify(payload), { qos: 1 });

  const get = (path: string, role = 'SERVICE') =>
    request(BASE_URL)
      .get(`${API_PREFIX}/device-diag/${path}`)
      .set('Authorization', bearerUser({ role }));

  beforeAll(async () => {
    prisma = createDb();
    await cleanup();
    await prisma.hardware.create({ data: { serial: SERIAL, firmware: '1.0.0' } });
    device = await connectAsync(process.env.MQTT_BROKER_URL!);
  });

  afterAll(async () => {
    await device?.endAsync();
    await cleanup();
    await prisma?.$disconnect();
  });

  it('เก็บ event และไม่เกิดแถวซ้ำเมื่อ message เดิมมาซ้ำ', async () => {
    const event = {
      serial: 'SPOOFED',
      severity: 'error',
      code: 'SENSOR_READ_FAIL',
      context: { probe: '1' },
      occurredAt: new Date(Date.now() + 7 * 3_600_000 - 60_000).toISOString(),
    };
    await publish('event', event);
    await publish('event', event);
    await publish('event', { ...event, code: 'LAST' });
    await waitFor(async () => (await prisma.deviceEvents.count({ where: { code: 'LAST' } })) > 0);

    const res = await get(`events?serial=${SERIAL}&code=SENSOR_READ_FAIL`);
    expect(res.status).toBe(200);
    expect(res.body.meta.total).toBe(1);
  });

  it('health อัปเดตเวอร์ชันของกล่อง และรายงานย้อนหลังไม่ทำให้เวอร์ชันถอยกลับ', async () => {
    const thaiClock = (msAgo: number) => new Date(Date.now() + 7 * 3_600_000 - msAgo).toISOString();
    await publish('health', { rssi: -60, firmware: '2.0.0', reportedAt: thaiClock(60_000) });
    await publish('health', { rssi: -70, firmware: '1.0.0', reportedAt: thaiClock(120_000) });
    await waitFor(
      async () => (await prisma.deviceHealth.count({ where: { serial: SERIAL } })) === 2,
    );
    await sleep(200);

    const hardware = await prisma.hardware.findUniqueOrThrow({ where: { serial: SERIAL } });
    expect(hardware.firmware).toBe('2.0.0');
    expect((await get(`health?serial=${SERIAL}`)).body.meta.total).toBe(2);
  });

  it.each(['ADMIN', 'USER'])('role %s อ่านไม่ได้', async (role) => {
    expect((await get('events', role)).status).toBe(403);
    expect((await get(`health?serial=${SERIAL}`, role)).status).toBe(403);
  });
});
