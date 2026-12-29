import request from 'supertest';
import {
  API_PREFIX,
  unwrap,
  BASE_URL,
  createDb,
  Db,
  recordMqtt,
  recordFcm,
  waitFor,
  sleep,
} from './utils/harness';
import { bearerDevice, bearerUser } from './utils/auth';
import {
  E2E_PREFIX,
  buildDevices,
  buildNotifications,
  cleanupByPrefix,
  seedDevice,
  serialFor,
} from './fixtures/seed-data';

describe('Notifications (e2e)', () => {
  let prisma: Db;
  let mqtt: Awaited<ReturnType<typeof recordMqtt>>;
  let fcm: Awaited<ReturnType<typeof recordFcm>>;

  /** รอข้อความจาก broker ครบตามจำนวน */
  const published = async <T>(recorder: { messages: T[] }, count = 1): Promise<T[]> => {
    await waitFor(() => recorder.messages.length >= count);
    return recorder.messages;
  };

  const serial = serialFor(E2E_PREFIX, 1);
  let deviceId: string;

  beforeAll(async () => {
    prisma = createDb();
    mqtt = await recordMqtt('notification/#');
    fcm = await recordFcm();

    await cleanupByPrefix(prisma, E2E_PREFIX);
    ({ deviceId } = await seedDevice(prisma, buildDevices(E2E_PREFIX)[0]));
  });

  afterAll(async () => {
    await cleanupByPrefix(prisma, E2E_PREFIX);
    await mqtt?.close();
    await fcm?.close();
    await prisma?.$disconnect();
  });

  beforeEach(async () => {
    // ให้ข้อความของเทสก่อนหน้ามาถึงให้หมดก่อนล้าง
    await sleep(200);
    mqtt.clear();
    fcm.clear();
  });

  describe('POST /notifications — fan-out ผ่าน MQTT + SSE + FCM (publish ผ่าน RabbitMQ)', () => {
    it('สร้าง notification แล้วบันทึกผล delivery ทั้งสองช่องทางกลับลง DB', async () => {
      const dto = buildNotifications(serial)[0];

      const res = await request(BASE_URL)
        .post(`${API_PREFIX}/notifications`)
        .set('Authorization', bearerDevice(serial))
        .send(dto);

      expect(res.status).toBe(201);
      const created = unwrap(res.body);
      expect(created.serial).toBe(serial);
      expect(created.message).toBe(dto.message);
      // พิสูจน์ว่า fan-out ทำงานและ service เขียนผลจริงกลับ DB (ไม่ได้ปล่อยเป็น false ค้างไว้)
      expect(created.deliveredSse).toBe(true);
      expect(created.deliveredFcm).toBe(true);

      const inDb = await prisma.notifications.findUnique({ where: { id: created.id } });
      expect(inDb!.deliveredSse).toBe(true);
      expect(inDb!.deliveredFcm).toBe(true);
    });

    it('publish ผ่าน MQTT topic ของ deviceId (จุดติดตั้ง) ไม่ใช่ serial ของกล่อง', async () => {
      const dto = buildNotifications(serial)[1];

      await request(BASE_URL)
        .post(`${API_PREFIX}/notifications`)
        .set('Authorization', bearerDevice(serial))
        .send(dto);

      const messages = await published(mqtt);
      expect(messages).toHaveLength(1);
      expect(messages[0].topic).toBe(`notification/${deviceId}`);
      expect(messages[0].payload).toMatchObject({ serial, message: dto.message });
    });

    it('publish เข้า RabbitMQ (fcm-push) ครั้งเดียว ให้ FCM service แยกต่างหากไปยิง push เอง', async () => {
      const dto = buildNotifications(serial)[2];

      await request(BASE_URL)
        .post(`${API_PREFIX}/notifications`)
        .set('Authorization', bearerDevice(serial))
        .send(dto);

      const messages = await published(fcm);
      expect(messages).toHaveLength(1);
      expect(messages[0].pattern).toBe('fcm-push');
      expect(messages[0].data).toMatchObject({
        serial,
        notification: { title: dto.message, body: dto.detail },
        data: { serial },
      });
    });

    it('notification ที่มี probe → payload fcm-push แนบ probe/probeId ไปใน data', async () => {
      await request(BASE_URL)
        .post(`${API_PREFIX}/notifications`)
        .set('Authorization', bearerDevice(serial))
        .send({ serial, message: 'PROBE/TEMP/OVER', detail: 'probe 2 อุณหภูมิเกิน', probe: '2' });

      const [{ data: payload }] = await published(fcm);
      expect(payload.data).toMatchObject({ probe: '2', probeId: expect.any(String) });
    });

    it('notification ที่ไม่มี probe → payload fcm-push ไม่ยัด key probe/probeId ว่างเข้า data', async () => {
      await request(BASE_URL)
        .post(`${API_PREFIX}/notifications`)
        .set('Authorization', bearerDevice(serial))
        .send({ serial, message: 'AC/OFF', detail: 'ไฟดับ' });

      const [{ data: payload }] = await published(fcm);
      expect(payload.data).not.toHaveProperty('probe');
      expect(payload.data).not.toHaveProperty('probeId');
    });

    it('ยิงสองคำขอติดกันด้วย serial ต่างกัน → แต่ละครั้ง publish payload ที่มี serial ถูกต้องของตัวเอง', async () => {
      const serial2 = serialFor(E2E_PREFIX, 2);
      await seedDevice(prisma, buildDevices(E2E_PREFIX)[1]);

      await request(BASE_URL)
        .post(`${API_PREFIX}/notifications`)
        .set('Authorization', bearerDevice(serial))
        .send({ serial, message: 'AC/OFF', detail: 'กล่อง 1' });

      await request(BASE_URL)
        .post(`${API_PREFIX}/notifications`)
        .set('Authorization', bearerDevice(serial2))
        .send({ serial: serial2, message: 'AC/OFF', detail: 'กล่อง 2' });

      const calls = await published(fcm, 2);
      expect(calls[0].data).toMatchObject({ serial });
      expect(calls[1].data).toMatchObject({ serial: serial2 });
    });

    it('ปฏิเสธ payload ที่ขาด message', async () => {
      const res = await request(BASE_URL)
        .post(`${API_PREFIX}/notifications`)
        .set('Authorization', bearerDevice(serial))
        .send({ serial });

      expect(res.status).toBe(400);
    });
  });

  describe('GET /notifications', () => {
    it('แต่ละรายการมี deviceName ทั้งแบบปกติและแบบ filter', async () => {
      for (const query of ['limit=5', 'limit=5&severity=info']) {
        const res = await request(BASE_URL)
          .get(`${API_PREFIX}/notifications?${query}`)
          .set('Authorization', bearerUser());

        expect(res.status).toBe(200);
        const items = unwrap(res.body);
        expect(items.length).toBeGreaterThan(0);
        for (const item of items) {
          expect(item.deviceName).toContain(E2E_PREFIX);
          expect(item).not.toHaveProperty('device');
        }
      }
    });
  });

  describe('GET /notifications/:serial', () => {
    it('คืนรายการของ serial นั้น เรียงจากใหม่ไปเก่า', async () => {
      const res = await request(BASE_URL)
        .get(`${API_PREFIX}/notifications/${serial}`)
        .set('Authorization', bearerUser());

      expect(res.status).toBe(200);
      const items = unwrap(res.body);
      expect(items.length).toBeGreaterThanOrEqual(3);
      expect(items.every((n: { serial: string }) => n.serial === serial)).toBe(true);

      const times = items.map((n: { createAt: string }) => new Date(n.createAt).getTime());
      expect(times).toEqual([...times].sort((a, b) => b - a));
    });

    it('คืน array ว่างเมื่อ serial ไม่มี notification', async () => {
      const res = await request(BASE_URL)
        .get(`${API_PREFIX}/notifications/${E2E_PREFIX}ไม่มีจริง`)
        .set('Authorization', bearerUser());

      expect(res.status).toBe(200);
      expect(unwrap(res.body)).toEqual([]);
    });
  });
});
