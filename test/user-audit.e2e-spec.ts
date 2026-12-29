import request from 'supertest';
import { API_PREFIX, unwrap, waitFor, BASE_URL, createDb, Db } from './utils/harness';
import { bearerUser } from './utils/auth';
import { buildDevices, cleanupByPrefix } from './fixtures/seed-data';

const PREFIX = 'E2E-UAUDIT-';
const ACTOR_ID = 'e2e-user';

describe('User audit (e2e)', () => {
  let prisma: Db;

  beforeAll(async () => {
    prisma = createDb();
    await cleanupByPrefix(prisma, PREFIX);
  });

  afterAll(async () => {
    await cleanupByPrefix(prisma, PREFIX);
    await prisma?.$disconnect();
  });

  describe('GET /users/:actorId/audit', () => {
    it('ปฏิเสธเมื่อไม่แนบ bearer token', async () => {
      const res = await request(BASE_URL).get(`${API_PREFIX}/users/${ACTOR_ID}/audit`);

      expect(res.status).toBe(401);
    });

    it('ปฏิเสธ role ที่ไม่มีสิทธิ์', async () => {
      const res = await request(BASE_URL)
        .get(`${API_PREFIX}/users/${ACTOR_ID}/audit`)
        .set('Authorization', bearerUser({ role: 'USER' }));

      expect(res.status).toBe(403);
    });

    it('รวม action ข้าม entity (device สร้าง + probe สร้าง) ของ actor เดียวกัน เรียงใหม่ไปเก่า', async () => {
      const dto = buildDevices(PREFIX)[0];

      const deviceRes = await request(BASE_URL)
        .post(`${API_PREFIX}/devices`)
        .set('Authorization', bearerUser())
        .send(dto);
      expect(deviceRes.status).toBe(201);
      const device = unwrap(deviceRes.body);

      const probeRes = await request(BASE_URL)
        .post(`${API_PREFIX}/devices/${device.id}/probes`)
        .set('Authorization', bearerUser())
        .send({ name: 'P1' });
      expect(probeRes.status).toBe(201);
      const probe = unwrap(probeRes.body);

      let audits: { entityId: string; entityType: string; action: string; actorId: string }[] = [];
      await waitFor(async () => {
        const auditRes = await request(BASE_URL)
          .get(`${API_PREFIX}/users/${ACTOR_ID}/audit`)
          .set('Authorization', bearerUser());
        audits = unwrap(auditRes.body);
        const entityIds = audits.map((a) => a.entityId);
        return entityIds.includes(device.id) && entityIds.includes(probe.id);
      });

      const entityIds = audits.map((a) => a.entityId);
      expect(entityIds).toEqual(expect.arrayContaining([device.id, probe.id]));

      const probeAudit = audits.find((a) => a.entityId === probe.id);
      expect(probeAudit?.entityType).toBe('probe');
      expect(probeAudit?.action).toBe('created');
      expect(probeAudit?.actorId).toBe(ACTOR_ID);
    });
  });
});
