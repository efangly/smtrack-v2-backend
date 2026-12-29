import { BadRequestException } from '@nestjs/common';
import { Prisma } from '../generated/prisma/client';
import { PrismaService } from '../prisma/prisma.service';
import { DeviceDiagService, MAX_CONTEXT_BYTES } from './device-diag.service';

describe('DeviceDiagService', () => {
  const prisma = {
    deviceEvents: { create: jest.fn() },
    deviceHealth: { create: jest.fn(), findFirst: jest.fn() },
    hardware: { updateMany: jest.fn() },
  };
  const service = new DeviceDiagService(prisma as unknown as PrismaService);
  const duplicate = new Prisma.PrismaClientKnownRequestError('dup', {
    code: 'P2002',
    clientVersion: 'test',
  });

  beforeEach(() => jest.resetAllMocks());

  it('recordEvent คืน false เมื่อเป็น message ซ้ำ', async () => {
    prisma.deviceEvents.create.mockRejectedValue(duplicate);

    await expect(service.recordEvent('SN1', { severity: 'error', code: 'X' })).resolves.toBe(false);
  });

  it('recordEvent ปฏิเสธ context ที่ใหญ่เกินกำหนด', async () => {
    const context = { dump: 'x'.repeat(MAX_CONTEXT_BYTES) };

    await expect(
      service.recordEvent('SN1', { severity: 'error', code: 'X', context }),
    ).rejects.toBeInstanceOf(BadRequestException);
    expect(prisma.deviceEvents.create).not.toHaveBeenCalled();
  });

  it('เวลาเครื่องที่ยังไม่ได้ตั้งถูกแทนด้วยเวลา server', async () => {
    await service.recordEvent('SN1', {
      severity: 'error',
      code: 'X',
      occurredAt: '1970-01-01T07:00:00+07:00',
    });

    expect(prisma.deviceEvents.create).toHaveBeenCalledWith({
      data: expect.objectContaining({ occurredAt: undefined }),
    });
  });

  it('recordHealth ไม่แตะ Hardware เมื่อมีรายงานที่ใหม่กว่าแล้ว', async () => {
    prisma.deviceHealth.findFirst.mockResolvedValue({ serial: 'SN1' });

    await service.recordHealth('SN1', { firmware: '1.0.0' });

    expect(prisma.hardware.updateMany).not.toHaveBeenCalled();
  });

  it('recordHealth อัปเดตเวอร์ชันของกล่อง', async () => {
    prisma.deviceHealth.findFirst.mockResolvedValue(null);

    await service.recordHealth('SN1', { firmware: '2.0.0' });

    expect(prisma.hardware.updateMany).toHaveBeenCalledWith({
      where: { serial: 'SN1', firmware: { not: '2.0.0' } },
      data: { firmware: '2.0.0' },
    });
  });
});
