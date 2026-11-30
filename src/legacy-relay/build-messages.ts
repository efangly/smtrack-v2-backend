import { LegacySyncPatterns as P } from '../legacy-sync/legacy-sync.patterns';
import { WALL_CLOCK_COLUMNS } from '../legacy-sync/legacy-time';
import { normalizeToUtcIso } from '../telemetry/dto/create-telemetry.dto';

/**
 * แปลงแถว outbox ของ "หนึ่ง transaction" → message ตาม docs/legacy-sync-contract.md (pure function)
 */
export type OutboxEntity = 'device' | 'probe' | 'config' | 'repair' | 'warranty';
export type LegacyRow = Record<string, unknown>;

export interface OutboxRow {
  id: string;
  entity: OutboxEntity;
  op: 'INSERT' | 'UPDATE' | 'DELETE';
  pk: string;
  old_row: LegacyRow | null;
  new_row: LegacyRow | null;
  occurred_at: Date;
}

export interface SyncMessage {
  pattern: string;
  data: Record<string, unknown>;
}

const PATTERNS: Record<OutboxEntity, { upserted: string; deleted: string }> = {
  device: { upserted: P.DEVICE_UPSERTED, deleted: P.DEVICE_DELETED },
  probe: { upserted: P.PROBE_UPSERTED, deleted: P.PROBE_DELETED },
  config: { upserted: P.CONFIG_UPSERTED, deleted: P.CONFIG_DELETED },
  repair: { upserted: P.REPAIR_UPSERTED, deleted: P.REPAIR_DELETED },
  warranty: { upserted: P.WARRANTY_UPSERTED, deleted: P.WARRANTY_DELETED },
};

/** คอลัมน์ timestamp ราย entity — ระบุชื่อ เพราะ `Warranties.installDate` เป็นข้อความอิสระ ห้ามแตะ */
const TIMESTAMP_COLUMNS: Record<OutboxEntity, string[]> = {
  device: ['createAt', 'installDate'],
  probe: ['createAt'],
  config: ['createAt'],
  repair: ['createAt'],
  warranty: ['createAt', 'expire'],
};

/**
 * `timestamp without time zone` ออกจาก to_jsonb โดยไม่มี offset ต้องใส่ให้ชัด ไม่ปล่อยให้ผู้รับ
 * ตีความตาม timezone ของเครื่องตัวเอง — ใช้กฎเดียวกับ legacy-backfill (readSourceRow):
 * คอลัมน์ที่เป็นนาฬิกาไทยได้ `+07:00` ที่เหลือเป็น UTC อยู่แล้ว
 */
function withOffset(column: string, value: unknown): unknown {
  if (typeof value !== 'string') return value;
  if (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?$/.test(value)) return value;
  const wallClock = (WALL_CLOCK_COLUMNS as readonly string[]).includes(column);
  return wallClock ? normalizeToUtcIso(value) : `${value}Z`;
}

function snapshot(entity: OutboxEntity, row: LegacyRow, occurredAt: Date): LegacyRow {
  const out: LegacyRow = { ...row };
  for (const column of TIMESTAMP_COLUMNS[entity]) {
    if (column in out) out[column] = withOffset(column, out[column]);
  }
  out.updateAt = occurredAt.toISOString();
  return out;
}

/** รวมหลาย event ของแถวเดียวกันใน transaction: ค่าเดิม = ตอนเริ่ม, ค่าใหม่/op = ตอนจบ */
function coalesce(rows: OutboxRow[]): OutboxRow[] {
  const byRow = new Map<string, OutboxRow>();
  for (const row of rows) {
    const key = `${row.entity}:${row.pk}`;
    const first = byRow.get(key);
    // Map คงลำดับตามการใส่ครั้งแรก — แถวแม่ที่ถูกสร้างก่อนจึงยังไปก่อนแถวลูก
    byRow.set(key, first ? { ...row, old_row: first.old_row } : row);
  }
  return [...byRow.values()];
}

interface Swap {
  removed: OutboxRow;
  installed: OutboxRow;
  staticName: string;
}

/** `staticName` ย้ายจากแถวหนึ่งไปอีกแถวใน transaction เดียว = changeDevice */
function findSwaps(rows: OutboxRow[]): Swap[] {
  const renamed = rows.filter(
    (r) =>
      r.entity === 'device' && r.op === 'UPDATE' && r.old_row?.staticName !== r.new_row?.staticName,
  );
  const used = new Set<OutboxRow>();
  const swaps: Swap[] = [];
  for (const removed of renamed) {
    if (used.has(removed)) continue;
    const staticName = removed.old_row?.staticName;
    const installed = renamed.find(
      (r) => r !== removed && !used.has(r) && r.new_row?.staticName === staticName,
    );
    if (!installed || typeof staticName !== 'string') continue;
    used.add(removed).add(installed);
    swaps.push({ removed, installed, staticName });
  }
  return swaps;
}

function toMessage(row: OutboxRow): SyncMessage {
  const patterns = PATTERNS[row.entity];
  if (row.op === 'DELETE') {
    const updateAt = row.occurred_at.toISOString();
    return {
      pattern: patterns.deleted,
      data:
        row.entity === 'device'
          ? { deviceId: row.pk, id: row.old_row?.id, updateAt }
          : { id: row.pk, updateAt },
    };
  }
  return {
    pattern: patterns.upserted,
    data: snapshot(row.entity, row.new_row ?? {}, row.occurred_at),
  };
}

export function buildMessages(rows: OutboxRow[]): SyncMessage[] {
  const latest = coalesce(rows);
  const swaps = findSwaps(latest);
  const swapped = new Set(swaps.flatMap((s) => [s.removed, s.installed]));

  const swapMessages = swaps.map(({ removed, installed, staticName }): SyncMessage => {
    const at = new Date(Math.max(+removed.occurred_at, +installed.occurred_at));
    return {
      pattern: P.DEVICE_SWAPPED,
      data: {
        staticName,
        removed: snapshot('device', removed.new_row ?? {}, at),
        installed: snapshot('device', installed.new_row ?? {}, at),
        updateAt: at.toISOString(),
      },
    };
  });

  // swap ต้องไปก่อน: v2 ต้องย้ายกล่องและปลด probe map ก่อน event ลบ/แก้ของแถวลูกใน transaction เดียวกัน
  return [...swapMessages, ...latest.filter((r) => !swapped.has(r)).map(toMessage)];
}
