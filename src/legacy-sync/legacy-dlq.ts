import type { ConfirmChannel } from 'amqplib';
import type { AppConfig } from '../config/configuration';

export interface QueuePair {
  queue: string;
  deadLetterQueue: string;
}

/** queue ที่ระบบเดิมยิง runtime event เข้าตรง ๆ (ADR-0008) */
export function runtimeQueues(config: AppConfig): QueuePair[] {
  return [config.rabbitmq.logQueue, config.rabbitmq.deviceOnlineQueue].map((queue) => ({
    queue,
    deadLetterQueue: `${queue}_dlq`,
  }));
}

export function allQueuePairs(config: AppConfig): QueuePair[] {
  const { queue, deadLetterQueue } = config.legacySync;
  return [{ queue, deadLetterQueue }, ...runtimeQueues(config)];
}

/**
 * ข้ามข้อความหัวคิวของ legacy sync: ย้ายไปเก็บใน DLQ เพื่อตรวจภายหลัง
 * ทำได้เฉพาะตอนไม่มี consumer — ไม่งั้นหัวคิวอยู่ในมือ consumer และจะหยิบได้ข้อความอื่นแทน
 *
 * @returns pattern ของข้อความที่ข้าม หรือ null ถ้า queue ว่าง
 */
export async function skipHead(
  channel: ConfirmChannel,
  from: string,
  to: string,
): Promise<string | null> {
  const { consumerCount } = await channel.checkQueue(from);
  if (consumerCount > 0) {
    throw new Error(`${from} ยังมี consumer ต่ออยู่ — ปิด LEGACY_SYNC_ENABLED ก่อน`);
  }
  await channel.checkQueue(to);
  const message = await channel.get(from, { noAck: false });
  if (!message) return null;
  channel.sendToQueue(to, message.content, {
    persistent: true,
    contentType: message.properties.contentType,
  });
  await channel.waitForConfirms();
  channel.ack(message);
  // อ่านเฉพาะชื่อ pattern มาแสดง ห้ามพิมพ์ payload (มี Wi-Fi password และ token)
  try {
    return String((JSON.parse(message.content.toString()) as { pattern?: unknown }).pattern);
  } catch {
    return '(อ่าน pattern ไม่ได้)';
  }
}

/**
 * ย้าย message จาก DLQ กลับเข้า queue เดิม — จำกัดตามจำนวน ณ ตอนเริ่ม เพื่อไม่ให้ message
 * ที่พังซ้ำวนกลับมาถูก replay ไม่จบ และ ack ต้นทางหลัง broker ยืนยันปลายทางแล้วเท่านั้น
 */
export async function replayQueue(
  channel: ConfirmChannel,
  from: string,
  to: string,
): Promise<number> {
  const { messageCount } = await channel.checkQueue(from);
  await channel.checkQueue(to);
  let moved = 0;
  while (moved < messageCount) {
    const message = await channel.get(from, { noAck: false });
    if (!message) break;
    channel.sendToQueue(to, message.content, {
      persistent: true,
      contentType: message.properties.contentType,
    });
    await channel.waitForConfirms();
    channel.ack(message);
    moved++;
  }
  return moved;
}
