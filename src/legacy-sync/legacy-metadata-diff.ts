import {
  LegacyConfigDto,
  LegacyDeviceDto,
  LegacyProbeDto,
  LegacyRepairDto,
  LegacyWarrantyDto,
} from './dto/legacy-snapshot.dto';
import {
  toConfigFields,
  toHardwareFields,
  toInstallPointFields,
  toProbeFields,
  toRepairFields,
  toWarrantyFields,
} from './legacy-mapper';
import type { LegacyEntity } from './legacy-sync.service';

/**
 * เทียบ "เนื้อหา" metadata ระหว่าง DB ของ smtrack-device-service กับ v2 (pure function)
 *
 * ค่าที่คาดหวังสร้างจาก mapper ตัวเดียวกับ consumer กฎเทียบจึงไม่หลุดจากกฎ sync
 * ผลลัพธ์มีแค่ชื่อ field ห้ามใส่ค่า เพราะแถวมี Wi-Fi password, token และข้อมูลลูกค้า
 */

export type Row = Record<string, unknown>;

/** tenant สาธิตสร้างใน v2 เอง กล่องของมันไม่มีในระบบเดิมโดยตั้งใจ */
const DEMO_TENANT_ID = 'TID-DEMO-APP';

export interface Finding {
  entity: LegacyEntity;
  /** staticName, `staticName#channel`, seq หรือ id ตาม entity */
  key: string;
  /** error = ไม่ผ่านเกณฑ์ cutover, warn = เกิดได้ตามการออกแบบ ให้คนดู */
  severity: 'error' | 'warn';
  message: string;
}

export interface LegacyMetadata {
  devices: Row[];
  /** มี `siteName` = staticName ของกล่องที่ probe ติดอยู่ */
  probes: Row[];
  /** มี `siteName` เช่นเดียวกับ probe */
  configs: Row[];
  /** มี `boxSerial` = serial ของกล่องที่จุด `devName` */
  repairs: Row[];
  warranties: Row[];
}

/** แถวของ v2 ที่ใช้ชื่อ field แบบ camelCase เหมือน mapper */
export interface V2Metadata {
  devices: Row[];
  probes: Row[];
  configs: Row[];
  repairs: Row[];
  warranties: Row[];
  /** แถวใน legacy_sync_map ที่ยังไม่ retired */
  claims: { entity: string; legacyId: string; targetId: string }[];
}

const keysOf = (fields: object): string[] => Object.keys(fields);
const empty = <T>(): T => ({}) as T;

/** field ที่ต้องอ่านจาก v2 — มาจาก mapper โดยตรง เพิ่ม field ใน mapper แล้วถูกเทียบเอง */
export const V2_FIELDS = {
  site: keysOf(toInstallPointFields(empty<LegacyDeviceDto>())),
  hardware: keysOf(toHardwareFields(empty<LegacyDeviceDto>())),
  probe: keysOf(toProbeFields(empty<LegacyProbeDto>())),
  config: keysOf(toConfigFields(empty<LegacyConfigDto>())),
  repair: keysOf(toRepairFields(empty<LegacyRepairDto>())),
  warranty: keysOf(toWarrantyFields(empty<LegacyWarrantyDto>())),
};

function normalize(value: unknown): unknown {
  if (value === undefined) return null;
  return value instanceof Date ? value.getTime() : value;
}

function differentFields(expected: Row, actual: Row): string[] {
  return Object.keys(expected).filter(
    (field) => normalize(expected[field]) !== normalize(actual[field]),
  );
}

const text = (value: unknown): string => String(value);
const probeKey = (site: unknown, channel: unknown) => `${text(site)}#${text(channel)}`;

interface Comparison {
  entity: LegacyEntity;
  legacy: { key: string; expected: Row; legacyId: string }[];
  v2: Row[];
  keyOfV2: (row: Row) => string;
  /** อธิบายแถว v2 ที่เกินและไม่มีแถว legacy ใดถืออยู่ */
  unclaimedExtra: string;
}

function compare(c: Comparison, claims: V2Metadata['claims']): Finding[] {
  const findings: Finding[] = [];
  const add = (key: string, severity: Finding['severity'], message: string) =>
    findings.push({ entity: c.entity, key, severity, message });

  const byKey = new Map(c.v2.map((row) => [c.keyOfV2(row), row]));
  const seen = new Set<string>();
  for (const { key, expected } of c.legacy) {
    if (seen.has(key)) {
      add(key, 'error', 'ระบบเดิมมีมากกว่าหนึ่งแถวที่คีย์นี้ แต่ v2 เก็บได้แถวเดียว');
      continue;
    }
    seen.add(key);
    const actual = byKey.get(key);
    if (!actual) {
      add(key, 'error', 'ไม่มีใน v2');
      continue;
    }
    const fields = differentFields(expected, actual);
    if (fields.length) add(key, 'error', `ค่าไม่ตรง: ${fields.join(', ')}`);
  }

  const claimed = new Set(claims.filter((x) => x.entity === c.entity).map((x) => x.targetId));
  for (const [key, row] of byKey) {
    if (seen.has(key)) continue;
    if (claimed.has(text(row.id))) {
      add(key, 'error', 'ระบบเดิมไม่มีแถวนี้แล้ว แต่ v2 ยังถือว่า sync อยู่');
    } else {
      add(key, 'warn', c.unclaimedExtra);
    }
  }
  return findings;
}

function compareDevices(legacy: Row[], v2: Row[]): Finding[] {
  const findings: Finding[] = [];
  const add = (key: string, severity: Finding['severity'], message: string) =>
    findings.push({ entity: 'device', key, severity, message });

  const bySite = new Map(v2.map((row) => [text(row.staticName), row]));
  for (const row of legacy) {
    const dto = row as unknown as LegacyDeviceDto;
    const key = dto.staticName;
    const actual = bySite.get(key);
    if (!actual) {
      add(key, 'error', 'ไม่มีใน v2');
      continue;
    }
    const expected = { ...toInstallPointFields(dto), ...toHardwareFields(dto), serial: dto.id };
    const fields = differentFields(expected, actual);
    if (fields.length) add(key, 'error', `ค่าไม่ตรง: ${fields.join(', ')}`);
    // online มาคนละเส้นทาง (device-online/offline) และเปลี่ยนตลอดเวลา จึงไม่ใช้ตัดสินผ่าน/ไม่ผ่าน
    if (normalize(actual.online) !== normalize(dto.online)) add(key, 'warn', 'online ไม่ตรง');
  }

  const legacySites = new Set(legacy.map((row) => text(row.staticName)));
  for (const [key, row] of bySite) {
    if (legacySites.has(key) || row.tenantId === DEMO_TENANT_ID) continue;
    if (row.serial === null) {
      add(key, 'warn', 'จุดว่างที่มีเฉพาะใน v2 (v2 ไม่ลบจุดติดตั้ง)');
    } else {
      add(key, 'error', 'มีกล่องติดตั้งใน v2 แต่ระบบเดิมไม่มีจุดนี้');
    }
  }
  return findings;
}

export function diffMetadata(legacy: LegacyMetadata, v2: V2Metadata): Finding[] {
  const targetOf = (entity: LegacyEntity) =>
    new Map(v2.claims.filter((c) => c.entity === entity).map((c) => [c.legacyId, c.targetId]));
  const warrantyTargets = targetOf('warranty');

  return [
    ...compareDevices(legacy.devices, v2.devices),
    ...compare(
      {
        entity: 'probe',
        legacy: legacy.probes.map((row) => ({
          key: probeKey(row.siteName, row.channel),
          expected: toProbeFields(row as unknown as LegacyProbeDto),
          legacyId: text(row.id),
        })),
        v2: v2.probes,
        keyOfV2: (row) => probeKey(row.siteName, row.channel),
        unclaimedExtra: 'มีเฉพาะใน v2 (สร้างจาก log หรือเหลือไว้รักษาประวัติหลังเปลี่ยนกล่อง)',
      },
      v2.claims,
    ),
    ...compare(
      {
        entity: 'config',
        legacy: legacy.configs.map((row) => ({
          key: text(row.siteName),
          expected: toConfigFields(row as unknown as LegacyConfigDto),
          legacyId: text(row.id),
        })),
        v2: v2.configs,
        keyOfV2: (row) => text(row.siteName),
        unclaimedExtra: 'มีเฉพาะใน v2',
      },
      v2.claims,
    ),
    ...compare(
      {
        entity: 'repair',
        legacy: legacy.repairs.map((row) => ({
          key: text(row.seq),
          // ประวัติซ่อมตามกล่อง จึงต้องตรวจ serial ด้วย
          expected: {
            ...toRepairFields(row as unknown as LegacyRepairDto),
            serial: row.boxSerial,
          },
          legacyId: text(row.id),
        })),
        v2: v2.repairs,
        keyOfV2: (row) => text(row.seq),
        unclaimedExtra: 'มีเฉพาะใน v2',
      },
      v2.claims,
    ),
    ...compare(
      {
        entity: 'warranty',
        legacy: legacy.warranties.map((row) => ({
          key: text(row.id),
          expected: {
            ...toWarrantyFields(row as unknown as LegacyWarrantyDto),
            serial: row.boxSerial,
          },
          legacyId: text(row.id),
        })),
        v2: v2.warranties,
        // ประกันไม่มีคีย์ธรรมชาติ จึงจับคู่ผ่าน map — แถวที่ไม่ถูก map ใช้ id ของ v2 และนับเป็นแถวเกิน
        keyOfV2: (row) => {
          const legacyId = [...warrantyTargets].find(([, target]) => target === row.id)?.[0];
          return legacyId ?? `v2:${text(row.id)}`;
        },
        unclaimedExtra: 'มีเฉพาะใน v2',
      },
      v2.claims,
    ),
  ];
}
