import { INestApplication } from '@nestjs/common';
import request from 'supertest';
import { PrismaService } from '../src/prisma/prisma.service';
import { API_PREFIX, createTestApp, unwrap } from './utils/create-test-app';
import { bearerUser } from './utils/auth';
import {
  E2E_PREFIX,
  buildDevices,
  buildLogs,
  cleanupByPrefix,
  seedDevice,
  seedProbe,
  serialFor,
  withDeviceId,
  withProbeId,
} from './fixtures/seed-data';

describe('Mobile (e2e)', () => {
  let app: INestApplication;
  let prisma: PrismaService;

  const serial = serialFor(E2E_PREFIX, 1);
  let deviceId: string;

  const admin = () => bearerUser({ role: 'ADMIN' });
  const otherTenant = () => bearerUser({ role: 'ADMIN', tenantId: 'e2e-other-tenant' });
  const get = (path: string, auth: string) =>
    request(app.getHttpServer()).get(`${API_PREFIX}${path}`).set('Authorization', auth);

  beforeAll(async () => {
    const ctx = await createTestApp();
    app = ctx.app;
    prisma = ctx.moduleRef.get(PrismaService);

    await cleanupByPrefix(prisma, E2E_PREFIX);
    ({ deviceId } = await seedDevice(prisma, buildDevices(E2E_PREFIX)[0]));
    const probe = await seedProbe(prisma, deviceId);

    // log ทุกชั่วโมงย้อนหลัง 30 ชม. — มีทั้งในและนอกช่วง 24 ชม.
    await prisma.logDays.createMany({
      data: withProbeId(withDeviceId(buildLogs(serial, 30), deviceId), probe.id),
    });

    const hoursAgo = (h: number) => new Date(Date.now() - h * 60 * 60 * 1000);
    await prisma.notifications.createMany({
      data: [1, 2, 3, 30].map((h) => ({
        serial,
        deviceId,
        message: `AC/OFF ${h}`,
        detail: `${h} ชั่วโมงก่อน`,
        createAt: hoursAgo(h),
      })),
    });
  });

  afterAll(async () => {
    await cleanupByPrefix(prisma, E2E_PREFIX);
    await app?.close();
  });

  it('GET /mobile คืนเฉพาะ 24 ชม. แบ่งหน้า เรียงใหม่ไปเก่า', async () => {
    const res = await get(`/mobile?deviceId=${deviceId}&limit=2`, admin());

    expect(res.status).toBe(200);
    const { data, meta } = res.body;
    expect(data.map((n: { message: string }) => n.message)).toEqual(['AC/OFF 1', 'AC/OFF 2']);
    expect(data[0].deviceName).toBe(`${E2E_PREFIX}Fridge 1`);
    expect(meta).toMatchObject({ total: 3, totalPages: 2 });
  });

  it('GET /mobile/department/:id คืน notificationCount 24 ชม. ไม่แนบรายการ', async () => {
    const res = await get('/mobile/department/OPD', admin());

    const device = unwrap(res.body).find((d: { id: string }) => d.id === deviceId);
    expect(device.notificationCount).toBe(3);
    expect(device.notification).toBeUndefined();
    expect(device.probe[0].log).toHaveLength(1);
  });

  it('GET /mobile/device/:serial/graph คืนเฉพาะ 24 ชม. จุดละ 3 field', async () => {
    const res = await get(`/mobile/device/${serial}/graph`, admin());

    expect(res.status).toBe(200);
    const [series] = unwrap(res.body);
    expect(series.points).toHaveLength(24);
    expect(Object.keys(series.points[0]).sort()).toEqual([
      'humidityDisplay',
      'sendTime',
      'tempDisplay',
    ]);
  });

  it('ผู้ใช้ต่าง tenant มองไม่เห็น', async () => {
    const list = await get(`/mobile?deviceId=${deviceId}`, otherTenant());
    expect(JSON.stringify(list.body)).not.toContain('AC/OFF');

    const graph = await get(`/mobile/device/${serial}/graph`, otherTenant());
    expect(graph.status).toBe(404);
  });
});
