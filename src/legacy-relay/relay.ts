import { buildMessages, OutboxRow, SyncMessage } from './build-messages';

/** ส่วนของ pg.Pool ที่ relay ใช้ */
export interface OutboxDb {
  query(sql: string, params?: unknown[]): Promise<{ rows: any[] }>;
}

export interface Publisher {
  /** resolve เมื่อ broker รับ message ครบและ route เข้า queue ได้ — ไม่งั้นต้อง throw */
  publish(messages: SyncMessage[]): Promise<void>;
}

/**
 * ส่ง transaction ที่เก่าที่สุดใน outbox หนึ่งรายการ แล้วจึงลบ (at-least-once: v2 รับซ้ำได้ด้วย LWW)
 * อ่านด้วย txid เพื่อให้ได้ครบทุกแถวของ transaction เสมอ ไม่ถูกตัดกลางด้วยขนาด batch
 *
 * @returns จำนวนแถว outbox ที่ส่งไป (0 = ว่าง)
 */
export async function relayNextTransaction(db: OutboxDb, publisher: Publisher): Promise<number> {
  const { rows } = await db.query(
    `SELECT id::text AS id, entity, op, pk, old_row, new_row, occurred_at
       FROM legacy_outbox
      WHERE txid = (SELECT txid FROM legacy_outbox ORDER BY id LIMIT 1)
      ORDER BY id`,
  );
  if (rows.length === 0) return 0;

  const outbox = rows as OutboxRow[];
  await publisher.publish(buildMessages(outbox));
  // ลบเฉพาะ id ที่อ่านมา ไม่ลบด้วย txid
  await db.query('DELETE FROM legacy_outbox WHERE id = ANY($1::bigint[])', [
    outbox.map((r) => r.id),
  ]);
  return outbox.length;
}
