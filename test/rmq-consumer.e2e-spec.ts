import { createDb, Db, publishRmq, queueDepth, waitFor } from './utils/harness';
import {
  E2E_PREFIX,
  buildDevices,
  cleanupByPrefix,
  seedDevice,
  serialFor,
} from './fixtures/seed-data';

/** ส่งเข้า log_queue ที่ server consume อยู่ — broker ของ stack ทดสอบใช้คนเดียว */
const QUEUE = () => process.env.RABBITMQ_LOG_QUEUE!;

describe('RabbitMQ consumer (e2e)', () => {
  let prisma: Db;

  const serial = serialFor(E2E_PREFIX, 1);

  /** รอจน queue ว่าง — ยืนยันว่าข้อความถูกส่งให้ consumer แล้ว */
  const queueIsDrained = async (): Promise<boolean> => (await queueDepth(QUEUE())) === 0;

  const emit = (pattern: string, data: unknown) => publishRmq(QUEUE(), pattern, data);

  beforeAll(async () => {
    prisma = createDb();
    await cleanupByPrefix(prisma, E2E_PREFIX);
    await seedDevice(prisma, buildDevices(E2E_PREFIX)[0]);
  });

  afterAll(async () => {
    await cleanupByPrefix(prisma, E2E_PREFIX);
    await prisma?.$disconnect();
  });

  it('device-log จาก RabbitMQ จริงถูกเขียนลง LogDays ผ่าน TelemetryService.ingest', async () => {
    await emit('device-log', {
      // field ของ legacy ที่ v2 ไม่มี — ต้องถูก whitelist ตัดทิ้ง ไม่ใช่ทำให้ทั้งข้อความตก
      id: 'legacy-uuid',
      createAt: '2026-08-01T00:00:00.000Z',
      serial,
      temp: 4.2,
      tempDisplay: 4.2,
      humidity: 55,
      door1: true,
      plug: true,
      internet: true,
      probe: '1',
      // float มาจากต้นทางที่ประกาศ @IsNumber — ต้องถูกปัดเป็น int (เป็น % ของแบตเตอรี่)
      battery: 86.6,
      // ไม่ระบุ timezone — ต้องถูกตีความเป็นเวลาไทย (Asia/Bangkok, UTC+7) เสมอตาม
      // normalizeToUtcIso() ไม่ใช่ UTC ตรง ๆ (ดู create-telemetry.dto.ts) — 10:00 ไทย = 03:00 UTC
      sendTime: '2026-08-01 10:00:00',
    });

    await waitFor(async () => (await prisma.logDays.count({ where: { serial } })) > 0, {
      retries: 60,
      intervalMs: 250,
    });

    const log = await prisma.logDays.findFirst({ where: { serial } });
    expect(log).not.toBeNull();
    expect(log?.temp).toBe(4.2);
    expect(log?.door1).toBe(true);
    expect(log?.battery).toBe(87);
    expect(log?.sendTime.toISOString()).toBe('2026-08-01T03:00:00.000Z');
    // ingest ประทับ deviceId/probeId ให้เอง — ยืนยันว่าเดินผ่าน business logic เดียวกับ MQTT/HTTP
    expect(log?.deviceId).not.toBeNull();
    expect(log?.probeId).not.toBeNull();
  });

  it('device-notification จาก legacy ถูกบันทึกพร้อม probe ที่ derive จาก message', async () => {
    await emit('device-notification', {
      id: 'legacy-uuid',
      status: false,
      createAt: '2026-08-01T00:00:00.000Z',
      serial,
      message: 'PROBE1/DOOR1/ON',
      detail: 'PROBE1: The door has been open for more than 15 minutes.',
    });

    await waitFor(async () => (await prisma.notifications.count({ where: { serial } })) > 0, {
      retries: 60,
      intervalMs: 250,
    });

    const notification = await prisma.notifications.findFirst({ where: { serial } });
    expect(notification).not.toBeNull();
    expect(notification?.message).toBe('PROBE1/DOOR1/ON');
    expect(notification?.detail).toBe('PROBE1: The door has been open for more than 15 minutes.');
    expect(notification?.probe).toBe('1');
    expect(notification?.probeId).not.toBeNull();
  });

  it('payload ที่ validate ไม่ผ่านถูก nack ทิ้ง ไม่ค้าง unacked แล้ว requeue วน', async () => {
    const before = await prisma.logDays.count({ where: { serial } });

    await emit('device-log', { serial, temp: 4, sendTime: 'not-a-date' });
    await emit('device-notification', { serial });

    await waitFor(queueIsDrained, { retries: 60, intervalMs: 250 });

    expect(await queueIsDrained()).toBe(true);
    expect(await prisma.logDays.count({ where: { serial } })).toBe(before);
    expect(await prisma.notifications.count({ where: { serial } })).toBe(1);
  });
});
