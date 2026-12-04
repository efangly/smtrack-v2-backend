/**
 * ตรวจและ replay dead-letter queue ช่วงรันคู่กับระบบเดิม
 *
 *   node dist/cli/legacy-dlq              แสดงจำนวนค้าง — exit 1 ถ้ามีค้าง (ใช้ alert จาก CronJob Failed)
 *   node dist/cli/legacy-dlq replay <queue>   ย้ายจาก DLQ ของ queue runtime กลับเข้า <queue>
 *   node dist/cli/legacy-dlq skip             ข้ามข้อความหัวคิวของ legacy sync ที่ทำให้คิวค้าง
 *
 * แก้สาเหตุที่ทำให้เข้า DLQ ก่อน replay เสมอ
 * legacy sync queue ห้าม replay: ต้องเรียงลำดับ ข้อความเก่าที่ต่อท้ายคิวกู้ข้อมูลคืนไม่ได้
 */
import 'dotenv/config';
import * as amqplib from 'amqplib';
import configuration from '../config/configuration';
import { allQueuePairs, replayQueue, runtimeQueues, skipHead } from '../legacy-sync/legacy-dlq';

async function main(): Promise<void> {
  const [command, queueName] = process.argv.slice(2);
  const config = configuration();
  const pairs = allQueuePairs(config);

  const conn = await amqplib.connect(config.rabbitmqUrl);
  try {
    const ch = await conn.createConfirmChannel();
    if (command === 'skip') {
      const { queue, deadLetterQueue } = config.legacySync;
      const pattern = await skipHead(ch, queue, deadLetterQueue);
      console.log(
        pattern === null
          ? `${queue} ว่าง ไม่มีอะไรให้ข้าม`
          : `skipped ${pattern} → ${deadLetterQueue} — ต้องตรวจข้อมูลฝั่ง v2 เทียบระบบเดิมเอง`,
      );
    } else if (command === 'replay') {
      const replayable = runtimeQueues(config);
      const pair = replayable.find((p) => p.queue === queueName);
      if (!pair) {
        throw new Error(`queue ต้องเป็นหนึ่งใน: ${replayable.map((p) => p.queue).join(', ')}`);
      }
      const { moved, stamped } = await replayQueue(ch, pair.deadLetterQueue, pair.queue);
      console.log(`replayed ${moved} message(s): ${pair.deadLetterQueue} → ${pair.queue}`);
      if (stamped) console.log(`เติม createAt จากเวลาเข้า DLQ ให้แจ้งเตือน ${stamped} รายการ`);
    } else {
      let total = 0;
      for (const pair of pairs) {
        const { messageCount } = await ch.checkQueue(pair.deadLetterQueue);
        total += messageCount;
        console.log(`${pair.deadLetterQueue}: ${messageCount}`);
      }
      if (total > 0) process.exitCode = 1;
    }
    await ch.close();
  } finally {
    await conn.close();
  }
}

main().catch((err) => {
  console.error(err instanceof Error ? err.message : err);
  process.exit(1);
});
