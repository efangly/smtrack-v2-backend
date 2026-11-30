import { DeviceAssignmentService } from '../device/device-assignment.service';
import { validatePayload } from '../consumer/validate-payload.util';
import { LegacySyncService } from './legacy-sync.service';
import { LegacyDeviceSwappedDto } from './dto/legacy-snapshot.dto';
import { createInMemoryPrisma, InMemoryPrisma } from './testing/in-memory-prisma';

/** เวลาเรียงตามลำดับที่ outbox จะประทับ */
const T = (n: number) => new Date(Date.UTC(2026, 0, 1, 0, 0, n));

const device = (
  deviceId: string,
  serial: string,
  staticName: string,
  n: number,
  status = true,
) => ({
  deviceId,
  id: serial,
  staticName,
  hospital: status ? 'TEN-1' : 'HID-DEVELOPMENT',
  ward: status ? 'DEP-1' : 'WID-DEVELOPMENT',
  status,
  seq: 1,
  firmware: '1.0.0',
  online: false,
  createAt: T(0),
  updateAt: T(n),
});

const probe = (id: string, sn: string, n: number, channel = '1', tempMax = 8) => ({
  id,
  sn,
  channel,
  tempMin: 2,
  tempMax,
  humiMin: 0,
  humiMax: 100,
  tempAdj: 0,
  humiAdj: 0,
  doorQty: 1,
  doorSound: true,
  notiDelay: 0,
  notiToNormal: true,
  notiMobile: true,
  notiRepeat: 1,
  firstDay: 'OFF' as const,
  secondDay: 'OFF' as const,
  thirdDay: 'OFF' as const,
  createAt: T(0),
  updateAt: T(n),
});

const config = (id: string, sn: string, ssid: string, n: number) => ({
  id,
  sn,
  dhcp: true,
  ssid,
  createAt: T(0),
  updateAt: T(n),
});

describe('LegacySyncService — changeDevice ของระบบเดิม (legacy.device.swapped)', () => {
  let prisma: InMemoryPrisma;
  let sync: LegacySyncService;

  beforeEach(() => {
    prisma = createInMemoryPrisma();
    const redis = { del: jest.fn(), delByPattern: jest.fn(), getOrSet: jest.fn() };
    const events = { emit: jest.fn() };
    const assignments = new DeviceAssignmentService(
      prisma as never,
      redis as never,
      events as never,
    );
    sync = new LegacySyncService(prisma as never, redis as never, events as never, assignments);
  });

  const point = (staticName: string) =>
    prisma.devices.rows.find((d) => d.staticName === staticName)!;
  const probesOf = (deviceId: string) => prisma.probes.rows.filter((p) => p.deviceId === deviceId);
  const configOf = (deviceId: string) => prisma.configs.rows.find((c) => c.deviceId === deviceId)!;
  const openAssignment = (deviceId: string) =>
    prisma.deviceAssignments.rows.find((a) => a.deviceId === deviceId && !a.endedAt);

  /** SITE-1 ติดกล่อง A (2 probe) และกล่อง B เป็นของสำรอง มี log ที่ SITE-1 อยู่แล้ว */
  async function seed() {
    await sync.upsertDevice(device('L-A', 'SN-A', 'SITE-1', 1));
    await sync.upsertDevice(device('L-B', 'SN-B', 'SPARE-B', 1, false));
    await sync.upsertProbe(probe('PA1', 'SN-A', 1, '1'));
    await sync.upsertProbe(probe('PA2', 'SN-A', 1, '2'));
    await sync.upsertProbe(probe('PB1', 'SN-B', 1, '1', 0));
    await sync.upsertConfig(config('CA', 'SN-A', 'hospital-wifi', 1));
    await sync.upsertConfig(config('CB', 'SN-B', 'factory-wifi', 1));
    const site = point('SITE-1');
    for (const p of probesOf(site.id)) {
      await prisma.logDays.create({ data: { deviceId: site.id, probeId: p.id } });
    }
    return { siteId: site.id as string, spareId: point('SPARE-B').id as string };
  }

  const swap = () => ({
    staticName: 'SITE-1',
    removed: device('L-A', 'SN-A', 'RANDOM-A', 12, false),
    installed: device('L-B', 'SN-B', 'SITE-1', 12),
    updateAt: T(12),
  });

  /** event ที่เหลือของ changeDevice ตามลำดับที่ระบบเดิมเขียน DB (relay ส่ง swap นำหน้า) */
  async function rest() {
    return [
      await sync.upsertConfig(config('CA', 'SN-A', 'factory-wifi', 13)),
      await sync.deleteProbe({ id: 'PA1', updateAt: T(13) }),
      await sync.deleteProbe({ id: 'PA2', updateAt: T(13) }),
      await sync.upsertConfig(config('CB', 'SN-B', 'hospital-wifi', 13)),
      await sync.upsertProbe(probe('PA-DEFAULT', 'SN-A', 14, '1', 0)),
      await sync.deleteProbe({ id: 'PB1', updateAt: T(15) }),
      await sync.upsertProbe(probe('PB-COPY1', 'SN-B', 16, '1')),
      await sync.upsertProbe(probe('PB-COPY2', 'SN-B', 17, '2')),
    ];
  }

  it('จุดติดตั้งอยู่ที่เดิมพร้อมประวัติ เปลี่ยนแค่กล่อง และกล่องเก่าย้ายไปจุดว่าง', async () => {
    const { siteId, spareId } = await seed();
    const probeIds = probesOf(siteId).map((p) => p.id);

    await sync.swapDevice(swap());
    await rest();

    expect(point('SITE-1')).toMatchObject({ id: siteId, serial: 'SN-B', tenantId: 'TEN-1' });
    expect(point('RANDOM-A')).toMatchObject({ id: spareId, serial: 'SN-A', status: false });
    expect(prisma.devices.rows).toHaveLength(2);
    // log เก่ายังผูกกับ probe เดิมของจุดนี้
    expect(prisma.logDays.rows.map((l) => l.probeId)).toEqual(probeIds);
    expect(probesOf(siteId).map((p) => [p.channel, p.tempMax])).toEqual([
      ['1', 8],
      ['2', 8],
    ]);
    expect(probesOf(spareId)).toHaveLength(1);
    expect(configOf(siteId).ssid).toBe('hospital-wifi');
    expect(configOf(spareId).ssid).toBe('factory-wifi');
  });

  it('บันทึกประวัติการติดตั้งด้วยเวลาที่สลับจริง ไม่ใช่เวลาที่ apply', async () => {
    const { siteId, spareId } = await seed();

    await sync.swapDevice(swap());

    expect(openAssignment(siteId)).toMatchObject({ serial: 'SN-B', startedAt: T(12) });
    expect(openAssignment(spareId)).toMatchObject({ serial: 'SN-A', startedAt: T(12) });
    const previous = prisma.deviceAssignments.rows.find(
      (a) => a.deviceId === siteId && a.serial === 'SN-A',
    );
    expect(previous?.endedAt).toEqual(T(12));
  });

  it('ส่งซ้ำได้โดยไม่เปลี่ยนผล', async () => {
    await seed();
    await sync.swapDevice(swap());
    await rest();
    const snapshot = JSON.stringify([
      prisma.devices.rows,
      prisma.probes.rows,
      prisma.deviceAssignments.rows,
    ]);

    await expect(sync.swapDevice(swap())).resolves.toBe('stale');
    await rest();

    expect(
      JSON.stringify([prisma.devices.rows, prisma.probes.rows, prisma.deviceAssignments.rows]),
    ).toBe(snapshot);
  });

  it.each(['probes', 'devices'] as const)('ล้มกลางทาง (%s) แล้ว replay จบงานได้', async (table) => {
    const { siteId, spareId } = await seed();
    const target = table === 'probes' ? prisma.probes.findMany : prisma.devices.update;
    const failing = jest.fn().mockRejectedValueOnce(new Error('db down'));
    if (table === 'probes') {
      prisma.probes.findMany = failing.mockImplementation(target as never);
    } else {
      // ล้มตอนอัปเดตจุดติดตั้งครั้งสุดท้าย หลัง assign ทั้งสองครั้งสำเร็จแล้ว
      const original = prisma.devices.update;
      prisma.devices.update = async (args) => {
        if (args.data.staticName === 'SITE-1' && failing.mock.calls.length === 0) {
          await failing();
        }
        return original(args);
      };
    }

    await expect(sync.swapDevice(swap())).rejects.toThrow('db down');
    await expect(sync.swapDevice(swap())).resolves.toBe('applied');

    expect(point('SITE-1')).toMatchObject({ id: siteId, serial: 'SN-B' });
    expect(point('RANDOM-A')).toMatchObject({ id: spareId, serial: 'SN-A' });
    expect(prisma.devices.rows).toHaveLength(2);
  });

  it('สลับกลับเป็นกล่องเดิมได้', async () => {
    const { siteId, spareId } = await seed();
    await sync.swapDevice(swap());
    await rest();

    await sync.swapDevice({
      staticName: 'SITE-1',
      removed: device('L-B', 'SN-B', 'RANDOM-B', 20, false),
      installed: device('L-A', 'SN-A', 'SITE-1', 20),
      updateAt: T(20),
    });

    expect(point('SITE-1')).toMatchObject({ id: siteId, serial: 'SN-A' });
    expect(point('RANDOM-B')).toMatchObject({ id: spareId, serial: 'SN-B' });
    expect(prisma.logDays.rows.every((l) => l.probeId)).toBe(true);
  });

  it('กล่องใหม่ไม่เคย sync มาก่อน: สร้างจุดว่างให้กล่องเก่า', async () => {
    await sync.upsertDevice(device('L-A', 'SN-A', 'SITE-1', 1));
    const siteId = point('SITE-1').id;

    await sync.swapDevice(swap());

    expect(point('SITE-1')).toMatchObject({ id: siteId, serial: 'SN-B' });
    expect(point('RANDOM-A')).toMatchObject({ serial: 'SN-A' });
    expect(prisma.devices.rows).toHaveLength(2);
  });

  it('ยังไม่เคย sync จุดนี้: apply เป็น snapshot ธรรมดาทั้งสองแถว', async () => {
    await expect(sync.swapDevice(swap())).resolves.toBe('applied');

    expect(point('SITE-1').serial).toBe('SN-B');
    expect(point('RANDOM-A').serial).toBe('SN-A');
  });

  it('validate payload แบบ nested และแปลงวันที่จาก JSON', async () => {
    const dto = await validatePayload(LegacyDeviceSwappedDto, JSON.parse(JSON.stringify(swap())));
    expect(dto.installed.updateAt).toBeInstanceOf(Date);
    await expect(
      validatePayload(LegacyDeviceSwappedDto, { ...swap(), installed: undefined }),
    ).rejects.toBeDefined();
  });
});
