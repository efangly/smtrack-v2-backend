/**
 * Legacy sync relay (ADR-0008): อ่าน `legacy_outbox` ใน DB ของ smtrack-device-service แล้ว publish
 * เข้า exchange `legacy.sync` — รัน replica เดียว (มี advisory lock กันรันซ้อน) จนถึง cutover
 *
 *   LEGACY_RELAY_DATABASE_URL=postgresql://legacy_relay@legacy/smtrack_device \
 *   LEGACY_RELAY_RABBITMQ_URL=amqp://publisher@broker:5672 \
 *   node dist/cli/legacy-relay
 *
 * ต้องติดตั้ง legacy-relay/sql/01-install.sql และสร้าง queue (`legacy-sync:setup`) ก่อน
 * error ใด ๆ = exit 1 ให้ orchestrator restart — แถวยังอยู่ใน outbox จนกว่าจะส่งสำเร็จ
 * ห้าม log เนื้อแถว/payload เพราะมี Wi-Fi password และ device token
 */
import 'dotenv/config';
import * as amqplib from 'amqplib';
import { Client } from 'pg';
import { createAmqpPublisher } from '../legacy-relay/amqp-publisher';
import { relayNextTransaction } from '../legacy-relay/relay';

/** ค่าอะไรก็ได้ที่คงที่ — ใช้เป็น key ของ advisory lock */
const LOCK_KEY = 730_001;
/** รายงานงานค้างทุกกี่ ms */
const REPORT_EVERY_MS = 60_000;

function required(name: string): string {
  const value = process.env[name];
  if (!value) throw new Error(`${name} is required`);
  return value;
}

async function main(): Promise<void> {
  const databaseUrl = required('LEGACY_RELAY_DATABASE_URL');
  const rabbitUrl = required('LEGACY_RELAY_RABBITMQ_URL');
  const exchange = process.env.RABBITMQ_LEGACY_EXCHANGE || 'legacy.sync';
  const idleMs = Number(process.env.LEGACY_RELAY_POLL_MS || 1000);

  let stopping = false;
  for (const signal of ['SIGINT', 'SIGTERM'] as const) {
    process.on(signal, () => (stopping = true));
  }

  const db = new Client({ connectionString: databaseUrl });
  await db.connect();
  const lock = await db.query('SELECT pg_try_advisory_lock($1) AS locked', [LOCK_KEY]);
  if (!lock.rows[0].locked) throw new Error('another legacy-relay instance is running');

  const connection = await amqplib.connect(rabbitUrl);
  connection.on('error', (err) => fail(err));
  const channel = await connection.createConfirmChannel();
  channel.on('error', (err) => fail(err));
  const publisher = createAmqpPublisher(channel, exchange);

  console.log(`legacy-relay started → exchange ${exchange}`);
  let sent = 0;
  let reportedAt = Date.now();

  while (!stopping) {
    const count = await relayNextTransaction(db, publisher);
    sent += count;
    if (Date.now() - reportedAt >= REPORT_EVERY_MS) {
      const pending = await db.query('SELECT count(*)::int AS n FROM legacy_outbox');
      console.log(`legacy-relay: sent ${sent} row(s), pending ${pending.rows[0].n}`);
      sent = 0;
      reportedAt = Date.now();
    }
    if (count === 0) await new Promise((resolve) => setTimeout(resolve, idleMs));
  }

  await channel.close();
  await connection.close();
  await db.end();
}

function fail(err: unknown): never {
  console.error(`legacy-relay failed: ${err instanceof Error ? err.message : String(err)}`);
  process.exit(1);
}

main().catch(fail);
