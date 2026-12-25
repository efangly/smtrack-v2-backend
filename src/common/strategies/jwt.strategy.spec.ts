import { ForbiddenException, UnauthorizedException } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { Request } from 'express';
import { JwtStrategy } from './jwt.strategy';

describe('JwtStrategy', () => {
  const createStrategy = (env: Record<string, string>) =>
    new JwtStrategy({ get: (key: string) => env[key] } as unknown as ConfigService);
  const strategy = createStrategy({ jwtSecret: 'test-secret', guestTenantId: 'demo' });
  const get = { method: 'GET' } as Request;

  const claims = {
    id: 'u1',
    name: 'user',
    role: 'USER',
    tenantId: 't1',
    departmentIds: ['OPD', 'ICU'],
    typ: 'access',
    products: ['smtrack', 'tlog'],
  };

  it('แปลง claim ของ auth-service เป็น scope — ไม่ส่ง tenantId/departmentIds ดิบต่อ', async () => {
    await expect(strategy.validate(get, claims)).resolves.toEqual({
      id: 'u1',
      name: 'user',
      role: 'USER',
      scope: { kind: 'TENANT', tenantId: 't1', departments: ['OPD', 'ICU'] },
    });
  });

  it.each([
    ['ไม่มี typ', { ...claims, typ: undefined }],
    ['refresh token', { ...claims, typ: 'refresh' }],
  ])('ปฏิเสธ token ที่ไม่ใช่ access token (%s)', async (_label, payload) => {
    await expect(strategy.validate(get, payload)).rejects.toBeInstanceOf(UnauthorizedException);
  });

  it('ปฏิเสธ token ของ role ที่ต้องมี tenant แต่ไม่มี tenantId (ไม่ใช่ให้เห็นทุกอย่าง)', async () => {
    await expect(
      strategy.validate(get, { ...claims, role: 'ADMIN', tenantId: undefined }),
    ).rejects.toBeInstanceOf(UnauthorizedException);
  });

  it('token เก่าแบบ wardId ไม่มี tenant จึงถูกปฏิเสธ', async () => {
    const legacy = { id: 'u1', name: 'user', role: 'USER', wardId: 'OPD', typ: 'access' };
    await expect(strategy.validate(get, legacy)).rejects.toBeInstanceOf(UnauthorizedException);
  });

  it('ปฏิเสธ token ที่ไม่มี claim products ด้วย 401 เพื่อให้ client refresh', async () => {
    await expect(strategy.validate(get, { ...claims, products: undefined })).rejects.toBeInstanceOf(
      UnauthorizedException,
    );
  });

  it.each([[[]], [['tlog']]])('403 เมื่อ tenant ไม่ได้เปิด product นี้ (%j)', async (products) => {
    await expect(strategy.validate(get, { ...claims, products })).rejects.toBeInstanceOf(
      ForbiddenException,
    );
  });

  describe('GUEST', () => {
    const guest = { ...claims, role: 'GUEST', departmentScope: 'ALL' };

    it.each(['GET', 'HEAD', 'OPTIONS'])(
      '%s เห็นเฉพาะ tenant demo แม้ token อ้าง tenant อื่น',
      async (method) => {
        await expect(strategy.validate({ method } as Request, guest)).resolves.toMatchObject({
          scope: { kind: 'TENANT', tenantId: 'demo', departments: 'ALL' },
        });
      },
    );

    it.each(['POST', 'PUT', 'PATCH', 'DELETE'])('403 เมื่อ %s', async (method) => {
      await expect(strategy.validate({ method } as Request, guest)).rejects.toBeInstanceOf(
        ForbiddenException,
      );
    });

    it('403 เมื่อไม่ได้ตั้ง GUEST_TENANT_ID — role อื่นยังใช้ได้', async () => {
      const unset = createStrategy({ jwtSecret: 'test-secret' });
      await expect(unset.validate(get, guest)).rejects.toBeInstanceOf(ForbiddenException);
      await expect(unset.validate(get, claims)).resolves.toMatchObject({ id: 'u1' });
    });

    it('role อื่นยังเขียนได้', async () => {
      await expect(strategy.validate({ method: 'POST' } as Request, claims)).resolves.toMatchObject(
        {
          scope: { tenantId: 't1' },
        },
      );
    });
  });
});
