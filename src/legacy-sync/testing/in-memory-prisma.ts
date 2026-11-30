/**
 * Prisma จำลองแบบเก็บ state สำหรับเทส legacy sync ที่ต้องดู "ผลรวมของลำดับ event"
 * (mock รายคำสั่งจับบั๊กแบบนี้ไม่ได้) — รองรับเฉพาะ query ที่ LegacySyncService กับ
 * DeviceAssignmentService ใช้ และบังคับ unique/foreign key เท่าที่มีผลกับพฤติกรรม
 */
type Row = Record<string, any>;
type Where = Record<string, any>;

const COMPOUND_KEYS = ['entity_legacyId', 'deviceId_channel'];

function matches(row: Row, where: Where = {}): boolean {
  return Object.entries(where).every(([key, cond]) => {
    if (COMPOUND_KEYS.includes(key)) return matches(row, cond as Where);
    if (cond && typeof cond === 'object' && !(cond instanceof Date)) {
      if ('not' in cond) return row[key] !== cond.not;
      if ('in' in cond) return (cond.in as unknown[]).includes(row[key]);
      if ('notIn' in cond) return !(cond.notIn as unknown[]).includes(row[key]);
      if ('lte' in cond) return row[key] <= cond.lte;
      throw new Error(`in-memory prisma: unsupported filter on ${key}`);
    }
    return (row[key] ?? null) === (cond ?? null);
  });
}

class Table {
  rows: Row[] = [];
  private counter = 0;

  constructor(
    private readonly name: string,
    private readonly uniques: string[][] = [],
    private readonly onDelete: (row: Row) => void = () => {},
  ) {}

  private assertUnique(candidate: Row, self?: Row): void {
    for (const fields of this.uniques) {
      if (fields.some((f) => candidate[f] == null)) continue;
      const clash = this.rows.find((r) => r !== self && fields.every((f) => r[f] === candidate[f]));
      if (clash) throw new Error(`Unique constraint failed: ${this.name}(${fields.join(',')})`);
    }
  }

  private copy = (row: Row): Row => ({ ...row });

  findUnique = async ({ where }: { where: Where }): Promise<any> => {
    const row = this.rows.find((r) => matches(r, where));
    return row ? this.copy(row) : null;
  };

  findFirst = this.findUnique;

  findFirstOrThrow = async (args: { where: Where }): Promise<any> => {
    const row = await this.findUnique(args);
    if (!row) throw new Error(`No ${this.name} found`);
    return row;
  };

  findMany = async ({ where }: { where?: Where } = {}): Promise<any[]> =>
    this.rows.filter((r) => matches(r, where)).map(this.copy);

  create = async ({ data }: { data: Row }): Promise<any> => {
    const row = { id: data.id ?? `${this.name}-${++this.counter}`, ...data };
    this.assertUnique(row);
    this.rows.push(row);
    return this.copy(row);
  };

  update = async ({ where, data }: { where: Where; data: Row }): Promise<any> => {
    const row = this.rows.find((r) => matches(r, where));
    if (!row) throw new Error(`Record to update not found in ${this.name}`);
    this.assertUnique({ ...row, ...data }, row);
    Object.assign(row, data);
    return this.copy(row);
  };

  updateMany = async ({ where, data }: { where?: Where; data: Row }) => {
    const targets = this.rows.filter((r) => matches(r, where));
    for (const row of targets) {
      this.assertUnique({ ...row, ...data }, row);
      Object.assign(row, data);
    }
    return { count: targets.length };
  };

  upsert = async ({ where, update, create }: { where: Where; update: Row; create: Row }) => {
    const exists = this.rows.some((r) => matches(r, where));
    return exists ? this.update({ where, data: update }) : this.create({ data: create });
  };

  delete = async ({ where }: { where: Where }): Promise<any> => {
    const index = this.rows.findIndex((r) => matches(r, where));
    if (index < 0) throw new Error(`Record to delete not found in ${this.name}`);
    const [row] = this.rows.splice(index, 1);
    this.onDelete(row);
    return this.copy(row);
  };

  deleteMany = async ({ where }: { where?: Where } = {}) => {
    const targets = this.rows.filter((r) => matches(r, where));
    this.rows = this.rows.filter((r) => !targets.includes(r));
    targets.forEach(this.onDelete);
    return { count: targets.length };
  };
}

export function createInMemoryPrisma() {
  const logDays = new Table('log_days');
  const prisma = {
    logDays,
    legacySyncMap: new Table('legacy_sync_map', [['entity', 'legacyId']]),
    hardware: new Table('hardware', [['serial']]),
    devices: new Table('devices', [['staticName'], ['serial']]),
    deviceAssignments: new Table('device_assignments'),
    // log_days.probe_id เป็น ON DELETE SET NULL — จุดที่ทำให้ประวัติหลุดจาก probe
    probes: new Table('probes', [['deviceId', 'channel']], (probe) => {
      logDays.rows.filter((l) => l.probeId === probe.id).forEach((l) => (l.probeId = null));
    }),
    configs: new Table('configs', [['deviceId']]),
    repairs: new Table('repairs', [['seq']]),
    warranties: new Table('warranties'),
    $executeRaw: async (..._args: unknown[]) => 0,
    $transaction: async <T>(fn: (tx: any) => Promise<T>): Promise<T> => fn(prisma),
  };
  return prisma;
}

export type InMemoryPrisma = ReturnType<typeof createInMemoryPrisma>;
