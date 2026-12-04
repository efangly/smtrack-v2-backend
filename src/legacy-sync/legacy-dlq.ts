import type { ConfirmChannel, MessagePropertyHeaders } from 'amqplib';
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

const NOTIFICATION_PATTERN = 'device-notification';
const BANGKOK_OFFSET_MS = 7 * 60 * 60 * 1000;

/** เวลาที่ broker ย้ายข้อความออกจาก `queue` เข้า DLQ (วินาทีแบบ epoch) จาก header x-death */
function deadLetteredAt(headers: MessagePropertyHeaders | undefined, queue: string) {
  const death = headers?.['x-death']?.find((entry) => entry.queue === queue);
  const time = death?.time as { value?: unknown } | undefined;
  return typeof time?.value === 'number' ? time.value : undefined;
}

export interface StampResult {
  content: Buffer;
  /** stamped = เติมเวลาให้แล้ว, unstamped = เป็นแจ้งเตือนที่ไม่มีเวลาและหาเวลาไม่ได้ */
  outcome: 'stamped' | 'unstamped' | 'unchanged';
}

/**
 * `device-notification` ของระบบเดิมไม่มี createAt — replay ตรง ๆ จะได้เวลาตอน replay
 * จึงเติมเวลาที่ข้อความเข้า DLQ (ใกล้เวลาที่เข้ามาจริง) ให้ก่อน เป็นเวลาไทยแบบไม่มี timezone
 * ตามรูปแบบที่ระบบเดิมส่ง (ดู normalizeToUtcIso)
 */
export function stampNotificationTime(
  content: Buffer,
  headers: MessagePropertyHeaders | undefined,
  queue: string,
): StampResult {
  let body: { pattern?: unknown; data?: Record<string, unknown> };
  try {
    body = JSON.parse(content.toString()) as typeof body;
  } catch {
    return { content, outcome: 'unchanged' };
  }
  const data = body?.data;
  if (body?.pattern !== NOTIFICATION_PATTERN || !data || typeof data !== 'object') {
    return { content, outcome: 'unchanged' };
  }
  if (data.createAt) return { content, outcome: 'unchanged' };

  const seconds = deadLetteredAt(headers, queue);
  if (seconds === undefined) return { content, outcome: 'unstamped' };

  const createAt = new Date(seconds * 1000 + BANGKOK_OFFSET_MS).toISOString().replace('Z', '');
  return {
    content: Buffer.from(JSON.stringify({ ...body, data: { ...data, createAt } })),
    outcome: 'stamped',
  };
}

export interface ReplayResult {
  moved: number;
  stamped: number;
}

/**
 * ย้าย message จาก DLQ กลับเข้า queue เดิม — จำกัดตามจำนวน ณ ตอนเริ่ม เพื่อไม่ให้ message
 * ที่พังซ้ำวนกลับมาถูก replay ไม่จบ และ ack ต้นทางหลัง broker ยืนยันปลายทางแล้วเท่านั้น
 */
export async function replayQueue(
  channel: ConfirmChannel,
  from: string,
  to: string,
): Promise<ReplayResult> {
  const { messageCount } = await channel.checkQueue(from);
  await channel.checkQueue(to);
  const result: ReplayResult = { moved: 0, stamped: 0 };
  while (result.moved < messageCount) {
    const message = await channel.get(from, { noAck: false });
    if (!message) break;
    const { content, outcome } = stampNotificationTime(
      message.content,
      message.properties.headers,
      to,
    );
    if (outcome === 'unstamped') {
      // ย้ายแล้วย้อนไม่ได้ — คืนเข้า DLQ แล้วหยุด ให้คนตรวจ header ก่อน
      channel.nack(message, false, true);
      throw new Error(
        `หยุด replay: แจ้งเตือนไม่มีเวลาและหาจาก x-death ไม่ได้ (ย้ายไปแล้ว ${result.moved} ข้อความ)`,
      );
    }
    channel.sendToQueue(to, content, {
      persistent: true,
      contentType: message.properties.contentType,
    });
    await channel.waitForConfirms();
    channel.ack(message);
    result.moved++;
    if (outcome === 'stamped') result.stamped++;
  }
  return result;
}
