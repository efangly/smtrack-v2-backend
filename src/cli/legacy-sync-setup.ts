/**
 * Legacy sync ขั้นที่ 1 (docs/legacy-sync-contract.md): สร้าง exchange + queue + DLQ + binding
 * ไว้ก่อน "โดยยังไม่ consume" — message ที่ publish เข้ามาจะค้างรอใน queue จนเปิด LEGACY_SYNC_ENABLED
 * และสร้าง DLQ ของ queue runtime (log_queue, device_online_queue) ด้วย
 *
 *   node dist/cli/legacy-sync-setup        (หรือ npm run legacy-sync:setup)
 *
 * idempotent — รันซ้ำได้ แต่ argument ของ queue ต้องตรงกับ buildRmqLegacySyncOptions เสมอ
 * (ใช้ legacySyncQueueArguments ตัวเดียวกัน) ไม่งั้น RabbitMQ จะตอบ PRECONDITION_FAILED
 *
 * queue runtime ตั้ง dead-letter ด้วย "policy" ไม่ใช่ queue argument เพราะ queue มีอยู่แล้ว
 * และผู้ประกาศ queue (รวมถึงระบบเดิม) ไม่ได้ส่ง argument นี้ — คำสั่ง policy ต้องรันบน broker เอง
 */
import 'dotenv/config';
import * as amqplib from 'amqplib';
import configuration from '../config/configuration';
import { LEGACY_SYNC_ROUTING_KEY, legacySyncQueueArguments } from '../config/rabbitmq.config';
import { runtimeQueues } from '../legacy-sync/legacy-dlq';

async function main(): Promise<void> {
  if (!process.env.RABBITMQ_URL) throw new Error('RABBITMQ_URL is required');
  const config = configuration();
  const { exchange, queue, deadLetterQueue } = config.legacySync;

  const conn = await amqplib.connect(config.rabbitmqUrl);
  try {
    const ch = await conn.createChannel();
    await ch.assertExchange(exchange, 'topic', { durable: true });
    await ch.assertQueue(deadLetterQueue, { durable: true });
    await ch.assertQueue(queue, {
      durable: true,
      arguments: legacySyncQueueArguments(deadLetterQueue),
    });
    await ch.bindQueue(queue, exchange, LEGACY_SYNC_ROUTING_KEY);
    const { messageCount } = await ch.checkQueue(queue);
    console.log(
      `ready: exchange=${exchange} (topic) → queue=${queue} [${LEGACY_SYNC_ROUTING_KEY}], ` +
        `dlq=${deadLetterQueue}; ${messageCount} message(s) waiting`,
    );

    console.log('\nรันบน broker เพื่อเปิด dead-letter ของ queue runtime (queue ละ 1 policy):');
    for (const runtime of runtimeQueues(config)) {
      await ch.assertQueue(runtime.deadLetterQueue, { durable: true });
      const definition = JSON.stringify({
        'dead-letter-exchange': '',
        'dead-letter-routing-key': runtime.deadLetterQueue,
      });
      console.log(
        `  rabbitmqctl set_policy dlq-${runtime.queue} '^${runtime.queue}$' ` +
          `'${definition}' --apply-to queues`,
      );
    }
    await ch.close();
  } finally {
    await conn.close();
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
