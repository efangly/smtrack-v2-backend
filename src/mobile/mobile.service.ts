import { Injectable } from '@nestjs/common';
import { Devices, LogDays, Notifications, Prisma, Probes } from '../generated/prisma/client';
import { PrismaService } from '../prisma/prisma.service';
import { RedisService } from '../redis/redis.service';
import { JwtPayloadDto } from '../common/dto/payload.dto';
import { deviceWhere, scopeKey } from '../common/auth/access-scope';
import { DeviceAssignmentService } from '../device/device-assignment.service';
import { GraphService, ProbeSeries } from '../graph/graph.service';
import { Paginated } from '../common/pagination/paginated.dto';
import { paginationSkip, toPaginated } from '../common/pagination/paginate.util';
import { resolveRange, TimeRange } from '../common/time/range.util';
import { QueryMobileNotificationDto } from './dto/query-mobile-notification.dto';
import { downsample } from './downsample.util';

export type MobileNotification = Notifications & { deviceName: string | null };

export type MobileDevice = Devices & {
  probe: (Probes & { log: LogDays[] })[];
  notificationCount: number;
};

export type MobileProbeSeries = Omit<ProbeSeries, 'points'> & {
  points: Pick<LogDays, 'sendTime' | 'tempDisplay' | 'humidityDisplay'>[];
};

/** แอป mobile แสดงเฉพาะข้อมูล 24 ชม.ล่าสุด (rolling window) */
const since = (): Date => resolveRange(TimeRange.DAY).from;

@Injectable()
export class MobileService {
  constructor(
    private readonly prisma: PrismaService,
    private readonly redis: RedisService,
    private readonly assignments: DeviceAssignmentService,
    private readonly graphService: GraphService,
  ) {}

  /** แจ้งเตือน 24 ชม.ล่าสุด แบ่งหน้า — กรองตาม scope (tenant/department) ของผู้ใช้ */
  async findNotification(
    query: QueryMobileNotificationDto,
    user: JwtPayloadDto,
  ): Promise<Paginated<MobileNotification>> {
    const { page = 1, limit = 20, deviceId } = query;
    const key = `mobile:notification:${scopeKey(user.scope)}:${deviceId ?? 'all'}:${page}:${limit}`;

    // cache เป็น {data, total} ธรรมดา — instance ของ Paginated หายไปหลังผ่าน JSON
    const { data, total } = await this.redis.getOrSet(key, 15, async () => {
      // เงื่อนไข scope อยู่คนละ field กับ deviceId จึง AND กันเสมอ — ขอ deviceId นอก scope ได้รายการว่าง
      const where: Prisma.NotificationsWhereInput = {
        createAt: { gte: since() },
        ...(deviceId ? { deviceId } : {}),
        ...(user.scope.kind === 'GLOBAL' ? {} : { device: deviceWhere(user.scope) }),
      };
      const [rows, total] = await Promise.all([
        this.prisma.notifications.findMany({
          where,
          include: { device: { select: { name: true } } },
          orderBy: { createAt: 'desc' },
          take: limit,
          skip: paginationSkip(query),
        }),
        this.prisma.notifications.count({ where }),
      ]);
      const data = rows.map(({ device, ...row }) => ({ ...row, deviceName: device?.name ?? null }));
      return { data, total };
    });
    return toPaginated(data, total, query);
  }

  /**
   * 1 device มีได้หลาย probe จึงต้องคืน "ค่าล่าสุดต่อ probe" ไม่ใช่แถวล่าสุดแถวเดียวของ device
   * (แบบเดิมได้ค่าของ probe ที่เผอิญส่งมาล่าสุด ตัวอื่นหายไปทั้งหมด)
   */
  findByDepartment(departmentId: string, user: JwtPayloadDto): Promise<MobileDevice[]> {
    // AND กับ scope แทนการรวม object — ไม่งั้น departmentId ที่ขอมาจะทับเงื่อนไข department ของ scope
    // department นอก scope จึงได้รายการว่าง ไม่ยืนยันว่ามีอยู่จริง
    const key = `mobile:dept:${departmentId}:${scopeKey(user.scope)}`;
    return this.redis.getOrSet(key, 15, async () => {
      const from = since();
      const devices = await this.prisma.devices.findMany({
        where: { AND: [deviceWhere(user.scope), { departmentId }] },
        include: {
          probe: {
            orderBy: { channel: 'asc' },
            // nested take ของ Prisma อาจตัดในหน่วยความจำ — ต้องจำกัดช่วงเวลา ไม่งั้นดึง log ทั้งหมด
            include: {
              log: { where: { sendTime: { gte: from } }, take: 1, orderBy: { sendTime: 'desc' } },
            },
          },
          // นับอย่างเดียว ไม่แนบรายการ (หลักหมื่นแถว) — รายการดึงผ่าน GET /mobile?deviceId=
          _count: { select: { notification: { where: { createAt: { gte: from } } } } },
        },
        orderBy: { seq: 'asc' },
      });
      return devices.map(({ _count, ...device }) => ({
        ...device,
        notificationCount: _count.notification,
      }));
    });
  }

  /**
   * กราฟย้อนหลัง 1 วันของจุดติดตั้ง — ตัดเหลือเฉพาะ field ที่แอปใช้วาด
   * เส้นที่เกิน 300 จุดถูกลดจุดโดยคงค่า min/max ไว้ (ค่าดิบครบดูได้ที่ /graph ของ dashboard)
   */
  async graph(serialOrName: string, user: JwtPayloadDto): Promise<MobileProbeSeries[]> {
    const deviceId = await this.assignments.resolveDeviceIdOrThrow(serialOrName, user.scope);
    const series = await this.graphService.series(deviceId, { range: TimeRange.DAY });
    return series.map((s) => ({
      ...s,
      points: downsample(s.points).map(({ sendTime, tempDisplay, humidityDisplay }) => ({
        sendTime,
        tempDisplay,
        humidityDisplay,
      })),
    }));
  }
}
