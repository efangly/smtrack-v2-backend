import { NotFoundException } from '@nestjs/common';
import { MobileService } from './mobile.service';
import { JwtPayloadDto } from '../common/dto/payload.dto';
import { PrismaService } from '../prisma/prisma.service';
import { RedisService } from '../redis/redis.service';
import { DeviceAssignmentService } from '../device/device-assignment.service';
import { GraphService } from '../graph/graph.service';

/** ผู้ใช้ใน tenant T1 — SUPER เห็นทุก tenant, departments 'ALL' = เห็นทั้ง tenant */
const userIn = (role: string, departments: 'ALL' | string[] = 'ALL'): JwtPayloadDto => ({
  id: 'u1',
  name: 'user',
  role,
  scope: role === 'SUPER' ? { kind: 'GLOBAL' } : { kind: 'TENANT', tenantId: 'T1', departments },
});

const NOW = new Date('2026-06-15T12:00:00.000Z');
const DAY_AGO = new Date('2026-06-14T12:00:00.000Z');

describe('MobileService', () => {
  let service: MobileService;
  let prisma: {
    devices: { findMany: jest.Mock };
    notifications: { findMany: jest.Mock; count: jest.Mock };
  };
  let redis: { getOrSet: jest.Mock };
  let assignments: { resolveDeviceIdOrThrow: jest.Mock };
  let graph: { series: jest.Mock };

  beforeEach(() => {
    jest.useFakeTimers().setSystemTime(NOW);
    prisma = {
      devices: { findMany: jest.fn().mockResolvedValue([]) },
      notifications: {
        findMany: jest.fn().mockResolvedValue([]),
        count: jest.fn().mockResolvedValue(0),
      },
    };
    redis = { getOrSet: jest.fn().mockImplementation((_key, _ttl, factory) => factory()) };
    assignments = { resolveDeviceIdOrThrow: jest.fn().mockResolvedValue('d1') };
    graph = { series: jest.fn().mockResolvedValue([]) };
    service = new MobileService(
      prisma as unknown as PrismaService,
      redis as unknown as RedisService,
      assignments as unknown as DeviceAssignmentService,
      graph as unknown as GraphService,
    );
  });

  afterEach(() => {
    jest.useRealTimers();
  });

  describe('findByDepartment', () => {
    it('AND department ที่ขอกับ scope — ไม่ให้ department ที่ขอทับเงื่อนไขของ scope', async () => {
      await service.findByDepartment('ICU', userIn('USER', ['OPD', 'ICU']));

      expect(prisma.devices.findMany).toHaveBeenCalledWith(
        expect.objectContaining({
          where: {
            AND: [
              { tenantId: 'T1', departmentId: { in: ['OPD', 'ICU'] } },
              { departmentId: 'ICU' },
            ],
          },
        }),
      );
    });

    it('ผู้ที่เห็นทั้ง tenant ได้เฉพาะ department นั้นใน tenant ตัวเอง (ชื่อซ้ำใน tenant อื่นไม่ติดมา)', async () => {
      await service.findByDepartment('ER', userIn('ADMIN'));

      expect(prisma.devices.findMany).toHaveBeenCalledWith(
        expect.objectContaining({ where: { AND: [{ tenantId: 'T1' }, { departmentId: 'ER' }] } }),
      );
    });

    it('คืนจำนวนแจ้งเตือน 24 ชม. แทนรายการ และจำกัด log ล่าสุดใน 24 ชม.', async () => {
      prisma.devices.findMany.mockResolvedValue([
        { id: 'd1', probe: [], _count: { notification: 12000 } },
      ]);

      const result = await service.findByDepartment('OPD', userIn('ADMIN'));

      expect(result).toEqual([{ id: 'd1', probe: [], notificationCount: 12000 }]);
      const [{ include }] = prisma.devices.findMany.mock.calls[0];
      expect(include.notification).toBeUndefined();
      expect(include._count.select.notification.where).toEqual({ createAt: { gte: DAY_AGO } });
      expect(include.probe.include.log.where).toEqual({ sendTime: { gte: DAY_AGO } });
    });

    it('cache แยกตาม scope — ผลของ tenant หนึ่งไม่หลุดไปให้อีก tenant', async () => {
      await service.findByDepartment('OPD', userIn('ADMIN'));
      await service.findByDepartment('OPD', userIn('SUPER'));

      const [first, second] = redis.getOrSet.mock.calls.map(([key]) => key);
      expect(first).not.toBe(second);
    });
  });

  describe('findNotification', () => {
    it('กรอง 24 ชม. แบ่งหน้า และแนบ deviceName', async () => {
      prisma.notifications.findMany.mockResolvedValue([
        { id: 'n1', device: { name: 'Fridge' } },
        { id: 'n2', device: null },
      ]);
      prisma.notifications.count.mockResolvedValue(45);

      const result = await service.findNotification({ page: 2, limit: 20 }, userIn('SUPER'));

      expect(prisma.notifications.findMany).toHaveBeenCalledWith(
        expect.objectContaining({ where: { createAt: { gte: DAY_AGO } }, take: 20, skip: 20 }),
      );
      expect(result.data).toEqual([
        { id: 'n1', deviceName: 'Fridge' },
        { id: 'n2', deviceName: null },
      ]);
      expect(result.meta).toEqual({ page: 2, limit: 20, total: 45, totalPages: 3 });
    });

    it('ขอ deviceId ยัง AND กับ scope เสมอ', async () => {
      await service.findNotification({ deviceId: 'd9' }, userIn('USER', ['OPD']));

      expect(prisma.notifications.count).toHaveBeenCalledWith({
        where: {
          createAt: { gte: DAY_AGO },
          deviceId: 'd9',
          device: { tenantId: 'T1', departmentId: { in: ['OPD'] } },
        },
      });
    });

    it('cache แยกตาม scope / หน้า / deviceId', async () => {
      await service.findNotification({}, userIn('USER', ['OPD', 'ICU']));
      await service.findNotification({}, userIn('USER', ['ICU', 'OPD']));
      await service.findNotification({}, userIn('USER', ['ER']));
      await service.findNotification({ page: 2 }, userIn('USER', ['ER']));
      await service.findNotification({ deviceId: 'd1' }, userIn('USER', ['ER']));

      const keys = redis.getOrSet.mock.calls.map(([key]) => key);
      expect(keys[0]).toBe(keys[1]);
      expect(new Set(keys).size).toBe(4);
    });
  });

  describe('graph', () => {
    it('ขอ series 1 วัน และตัด point เหลือ field ที่ใช้วาด', async () => {
      const sendTime = new Date(NOW);
      graph.series.mockResolvedValue([
        {
          probeId: 'p1',
          channel: '1',
          points: [{ id: 'l1', sendTime, tempDisplay: 4, humidityDisplay: 50, battery: 90 }],
        },
      ]);

      const result = await service.graph('SN-1', userIn('ADMIN'));

      expect(graph.series).toHaveBeenCalledWith('d1', { range: '1d' });
      expect(result).toEqual([
        {
          probeId: 'p1',
          channel: '1',
          points: [{ sendTime, tempDisplay: 4, humidityDisplay: 50 }],
        },
      ]);
    });

    it('อุปกรณ์นอก scope → 404 และไม่ query กราฟ', async () => {
      assignments.resolveDeviceIdOrThrow.mockRejectedValue(new NotFoundException());

      await expect(service.graph('SN-1', userIn('ADMIN'))).rejects.toThrow(NotFoundException);
      expect(graph.series).not.toHaveBeenCalled();
    });
  });
});
