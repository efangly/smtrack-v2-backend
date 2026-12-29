import request from 'supertest';
import { API_PREFIX, BASE_URL, createDb, Db, recordFcm, unwrap, waitFor } from './utils/harness';
import { bearerDevice } from './utils/auth';
import {
  E2E_PREFIX,
  buildDevices,
  cleanupByPrefix,
  seedDevice,
  serialFor,
} from './fixtures/seed-data';

/**
 * ⚠️ ต้องตั้งก่อน createTestApp() เพราะ configuration.ts อ่าน process.env ตอน ConfigModule init
 *
 * ห้ามให้เทสไปแย่ง consume `fcm_notification_queue` ตัวจริง — ใช้ queue แยกชื่อเฉพาะของเทส
 * เหมือนแนวทางของ test/rmq-consumer.e2e-spec.ts
 */
describe('RabbitMQ FCM publish (e2e, real broker)', () => {
  let prisma: Db;
  let fcm: Awaited<ReturnType<typeof recordFcm>>;

  const serial = serialFor(E2E_PREFIX, 1);

  beforeAll(async () => {
    prisma = createDb();
    await cleanupByPrefix(prisma, E2E_PREFIX);
    await seedDevice(prisma, buildDevices(E2E_PREFIX)[0]);
    fcm = await recordFcm();
  });

  afterAll(async () => {
    await fcm?.close();
    await cleanupByPrefix(prisma, E2E_PREFIX);
    await prisma?.$disconnect();
  });

  it('POST /notifications publish message ไปถึง queue จริงด้วย pattern fcm-push', async () => {
    const res = await request(BASE_URL)
      .post(`${API_PREFIX}/notifications`)
      .set('Authorization', bearerDevice(serial))
      .send({ serial, message: 'Temperature high', detail: 'temp 8.5C exceeded threshold' });

    expect(res.status).toBe(201);
    const created = unwrap(res.body);

    await waitFor(() => fcm.messages.length > 0);

    expect(fcm.messages).toHaveLength(1);
    expect(fcm.messages[0].pattern).toBe('fcm-push');
    const received = fcm.messages[0].data;
    expect(received.serial).toBe(serial);
    // ใช้เลือกผู้รับและเป็นหัวข้อ push
    expect(received).toHaveProperty('deviceName');
    expect(received).toHaveProperty('departmentId');
    expect(received.notification).toEqual({
      title: 'Temperature high',
      body: 'temp 8.5C exceeded threshold',
    });
    expect(received.data.notificationId).toBe(created.id);
    expect(received.data.serial).toBe(serial);

    // deliveredFcm=true ต้องคู่กับ message ที่ไปถึง queue จริง ไม่ใช่แค่ HTTP 201
    expect(created.deliveredFcm).toBe(true);
  });
});
