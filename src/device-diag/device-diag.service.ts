import { BadRequestException, Injectable, Logger } from '@nestjs/common';
import { DeviceEvents, DeviceHealth, Prisma } from '../generated/prisma/client';
import { PrismaService } from '../prisma/prisma.service';
import { Paginated } from '../common/pagination/paginated.dto';
import { paginationSkip, toPaginated } from '../common/pagination/paginate.util';
import { DeviceEventDto } from './dto/device-event.dto';
import { DeviceHealthDto } from './dto/device-health.dto';
import { QueryDeviceEventsDto, QueryDeviceHealthDto } from './dto/query-diag.dto';

export const MAX_CONTEXT_BYTES = 4096;
const EARLIEST_DEVICE_TIME = Date.UTC(2020, 0, 1);
const MAX_CLOCK_AHEAD_MS = 24 * 60 * 60 * 1000;

@Injectable()
export class DeviceDiagService {
  private readonly logger = new Logger(DeviceDiagService.name);

  constructor(private readonly prisma: PrismaService) {}

  /** คืน false เมื่อเป็น message ซ้ำ (QoS 1 redeliver) */
  async recordEvent(serial: string, dto: DeviceEventDto): Promise<boolean> {
    if (dto.context && Buffer.byteLength(JSON.stringify(dto.context)) > MAX_CONTEXT_BYTES) {
      throw new BadRequestException(`context ใหญ่เกิน ${MAX_CONTEXT_BYTES} bytes`);
    }
    return this.insertOnce(() =>
      this.prisma.deviceEvents.create({
        data: {
          serial,
          occurredAt: this.deviceTime(serial, dto.occurredAt),
          severity: dto.severity,
          code: dto.code,
          message: dto.message,
          context: dto.context as Prisma.InputJsonValue | undefined,
          firmware: dto.firmware,
          count: dto.count,
        },
      }),
    );
  }

  async recordHealth(serial: string, dto: DeviceHealthDto): Promise<boolean> {
    const reportedAt = this.deviceTime(serial, dto.reportedAt) ?? new Date();
    const stored = await this.insertOnce(() =>
      this.prisma.deviceHealth.create({
        data: {
          serial,
          reportedAt,
          rssi: dto.rssi,
          freeHeap: dto.freeHeap,
          uptime: dto.uptime,
          battery: dto.battery,
          firmware: dto.firmware,
        },
      }),
    );
    if (stored && dto.firmware) {
      await this.syncFirmware(serial, dto.firmware, reportedAt);
    }
    return stored;
  }

  async findEvents(query: QueryDeviceEventsDto): Promise<Paginated<DeviceEvents>> {
    const where: Prisma.DeviceEventsWhereInput = {
      serial: query.serial,
      severity: query.severity,
      code: query.code,
      occurredAt: this.timeRange(query.from, query.to),
    };
    const [data, total] = await Promise.all([
      this.prisma.deviceEvents.findMany({
        where,
        orderBy: { occurredAt: 'desc' },
        skip: paginationSkip(query),
        take: query.limit ?? 20,
      }),
      this.prisma.deviceEvents.count({ where }),
    ]);
    return toPaginated(data, total, query);
  }

  async findHealth(query: QueryDeviceHealthDto): Promise<Paginated<DeviceHealth>> {
    const where: Prisma.DeviceHealthWhereInput = {
      serial: query.serial,
      reportedAt: this.timeRange(query.from, query.to),
    };
    const [data, total] = await Promise.all([
      this.prisma.deviceHealth.findMany({
        where,
        orderBy: { reportedAt: 'desc' },
        skip: paginationSkip(query),
        take: query.limit ?? 20,
      }),
      this.prisma.deviceHealth.count({ where }),
    ]);
    return toPaginated(data, total, query);
  }

  /**
   * นาฬิกาเครื่องที่ยังไม่ได้ตั้ง (เช่น 1970) หรือล้ำอนาคต จะทำให้แถวโดน retention ลบทันทีหรือ
   * ค้างอยู่บนสุดตลอด — กรณีนั้นคืน undefined ให้ใช้เวลา server แทน
   */
  private deviceTime(serial: string, value?: string): Date | undefined {
    if (!value) return undefined;
    const time = new Date(value);
    const ms = time.getTime();
    if (ms < EARLIEST_DEVICE_TIME || ms > Date.now() + MAX_CLOCK_AHEAD_MS) {
      this.logger.warn(`${serial} ส่งเวลาผิดปกติ (${value}) — ใช้เวลา server แทน`);
      return undefined;
    }
    return time;
  }

  private async insertOnce(insert: () => Promise<unknown>): Promise<boolean> {
    try {
      await insert();
      return true;
    } catch (err) {
      if (err instanceof Prisma.PrismaClientKnownRequestError && err.code === 'P2002') {
        return false;
      }
      throw err;
    }
  }

  /** อัปเดตเวอร์ชันที่กล่องใช้อยู่ — ข้ามรายงานย้อนหลังที่เก่ากว่าของที่มีแล้ว */
  private async syncFirmware(serial: string, firmware: string, reportedAt: Date): Promise<void> {
    const newer = await this.prisma.deviceHealth.findFirst({
      where: { serial, reportedAt: { gt: reportedAt }, firmware: { not: null } },
      select: { serial: true },
    });
    if (newer) return;
    await this.prisma.hardware.updateMany({
      where: { serial, firmware: { not: firmware } },
      data: { firmware },
    });
  }

  private timeRange(from?: string, to?: string): Prisma.DateTimeFilter | undefined {
    if (!from && !to) return undefined;
    return { gte: from ? new Date(from) : undefined, lte: to ? new Date(to) : undefined };
  }
}
