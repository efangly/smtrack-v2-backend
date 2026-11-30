import { DeviceAssignmentService } from '../device/device-assignment.service';
import { LegacySyncService } from './legacy-sync.service';
import { createInMemoryPrisma, InMemoryPrisma } from './testing/in-memory-prisma';

const CREATED = new Date('2026-03-17T03:14:09.584Z');
const T = (n: number) => new Date(Date.UTC(2026, 3, 1, 0, 0, n));

const warranty = (id: string, invoice: string, n: number) => ({
  id,
  devName: 'SITE-1',
  invoice,
  expire: T(0),
  status: true,
  createAt: CREATED,
  updateAt: T(n),
});

describe('LegacySyncService — ประกันที่ devName และ createAt ตรงกัน', () => {
  let prisma: InMemoryPrisma;
  let sync: LegacySyncService;
  const invoices = () => prisma.warranties.rows.map((w) => w.invoice).sort();

  beforeEach(async () => {
    prisma = createInMemoryPrisma();
    const redis = { del: jest.fn(), delByPattern: jest.fn(), getOrSet: jest.fn() };
    const events = { emit: jest.fn() };
    const assignments = new DeviceAssignmentService(
      prisma as never,
      redis as never,
      events as never,
    );
    sync = new LegacySyncService(prisma as never, redis as never, events as never, assignments);
    await sync.upsertDevice({
      deviceId: 'L-A',
      id: 'SN-A',
      staticName: 'SITE-1',
      hospital: 'TEN-1',
      ward: 'DEP-1',
      status: true,
      seq: 1,
      firmware: '1.0.0',
      online: false,
      createAt: T(0),
      updateAt: T(1),
    });
  });

  it('สองใบในระบบเดิมต้องเป็นสองแถวใน v2 ไม่เขียนทับกัน', async () => {
    await sync.upsertWarranty(warranty('W-1', 'INV-1', 1));
    await sync.upsertWarranty(warranty('W-2', 'INV-2', 1));

    expect(invoices()).toEqual(['INV-1', 'INV-2']);

    await sync.upsertWarranty(warranty('W-2', 'INV-2-edited', 2));
    expect(invoices()).toEqual(['INV-1', 'INV-2-edited']);
  });

  it('แถวที่ migrate ไว้ก่อนโดยไม่มี map ยังถูก claim ได้ ใบละหนึ่งแถว', async () => {
    for (const invoice of ['INV-1', 'INV-2']) {
      await prisma.warranties.create({
        data: { serial: 'SN-A', devName: 'SITE-1', createAt: CREATED, invoice },
      });
    }

    await sync.upsertWarranty(warranty('W-1', 'INV-1', 1));
    await sync.upsertWarranty(warranty('W-2', 'INV-2', 1));

    expect(prisma.warranties.rows).toHaveLength(2);
    expect(invoices()).toEqual(['INV-1', 'INV-2']);
  });
});
