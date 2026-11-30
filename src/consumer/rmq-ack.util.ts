import { Logger } from '@nestjs/common';
import { RmqContext } from '@nestjs/microservices';

const logger = new Logger('RmqAck');

/** หน่วงก่อนลองใหม่แต่ละครั้ง เมื่อเป็น error ชั่วคราว */
const RETRY_DELAYS_MS = [500, 2_000, 5_000];

/** DB ต่อไม่ได้/หมด pool/ชน transaction — ลองใหม่แล้วมีโอกาสสำเร็จ */
const TRANSIENT_CODES = new Set([
  'P1001',
  'P1002',
  'P1008',
  'P1017',
  'P2024',
  'P2034',
  'ECONNREFUSED',
  'ECONNRESET',
  'ETIMEDOUT',
  '08006',
  '57P01',
  '40001',
  '40P01',
]);

const SECRET_KEY = /pass|pwd|token|secret/i;

export function isTransientError(error: unknown): boolean {
  if (!(error instanceof Error)) return false;
  const code = (error as Error & { code?: string }).code;
  return (
    (!!code && TRANSIENT_CODES.has(code)) ||
    error.name === 'PrismaClientInitializationError' ||
    /connection terminated|can't reach database server/i.test(error.message)
  );
}

/** payload ของ legacy sync มี Wi-Fi password และ device token — ห้ามลง log */
export function redact(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(redact);
  if (!value || typeof value !== 'object') return value;
  return Object.fromEntries(
    Object.entries(value).map(([key, v]) => [
      key,
      SECRET_KEY.test(key) && v != null ? '[redacted]' : redact(v),
    ]),
  );
}

/**
 * รัน operation แล้ว ack เมื่อสำเร็จ / nack แบบไม่ requeue เมื่อพัง
 * - error ชั่วคราว: ลองใหม่ในตัว handler ก่อน (ไม่ requeue เพื่อไม่ให้ลำดับสลับ) — operation ต้องรันซ้ำได้
 * - error อื่น (payload ผิดรูปแบบ ฯลฯ): ลองใหม่ไปก็ไม่สำเร็จ nack ทันที
 *   message จะเข้า DLQ ถ้า queue ตั้ง dead-letter ไว้ (ดู cli/legacy-sync-setup)
 *
 * ใช้ร่วมกันทุก RabbitMQ consumer handler เพื่อไม่ให้ ack/nack logic ซ้ำ
 */
export async function ackOrNack(
  context: RmqContext,
  eventName: string,
  payload: unknown,
  operation: () => Promise<unknown>,
  retryDelaysMs: readonly number[] = RETRY_DELAYS_MS,
): Promise<void> {
  const channel = context.getChannelRef();
  const message = context.getMessage();
  for (let attempt = 0; ; attempt++) {
    try {
      await operation();
      channel.ack(message);
      return;
    } catch (error) {
      if (isTransientError(error) && attempt < retryDelaysMs.length) {
        logger.warn(`${eventName}: transient error, retry ${attempt + 1}`);
        await new Promise((resolve) => setTimeout(resolve, retryDelaysMs[attempt]));
        continue;
      }
      logger.error(
        `Failed to process ${eventName}: ${JSON.stringify(redact(payload))}`,
        error instanceof Error ? error.stack : String(error),
      );
      channel.nack(message, false, false);
      return;
    }
  }
}

/** หน่วงก่อนคืนข้อความเข้า queue: 1s, 2s, 4s, … สูงสุด 30s */
export function holdDelayMs(failures: number): number {
  return Math.min(1_000 * 2 ** Math.min(failures - 1, 5), 30_000);
}

/**
 * สำหรับ queue ที่ "ห้ามข้ามข้อความ" (legacy sync, ADR-0008): สำเร็จ = ack, พัง = หน่วงแล้วคืนข้อความ
 * เข้า queue เดิม ไม่ dead-letter
 *
 * ถ้าปล่อยให้ข้อความถัดไปทำต่อ ผลอาจเสียหายถาวร เช่น swap พังแล้ว event ลบ probe ที่ตามมาถูก apply
 * จะลบ probe ของจุดติดตั้ง ทำให้ probe_id ของ log เก่าเป็น NULL และ replay กู้คืนไม่ได้
 * ต้องใช้กับ consumer ที่ prefetch 1 + single active consumer เท่านั้น ข้อความที่ requeue จึงกลับมาเป็นหัวคิว
 *
 * @returns true = ack แล้ว
 */
export async function ackOrHold(
  context: RmqContext,
  eventName: string,
  payload: unknown,
  operation: () => Promise<unknown>,
  failures: number,
  delayMs: (failures: number) => number = holdDelayMs,
): Promise<boolean> {
  const channel = context.getChannelRef();
  const message = context.getMessage();
  try {
    await operation();
    channel.ack(message);
    return true;
  } catch (error) {
    const attempt = failures + 1;
    const wait = delayMs(attempt);
    logger.error(
      `${eventName} failed (attempt ${attempt}) — queue หยุดรอที่ข้อความนี้ ลองใหม่ใน ${wait}ms` +
        // payload ลง log ครั้งแรกครั้งเดียว พอให้ตามหาต้นเหตุ
        (attempt === 1 ? `: ${JSON.stringify(redact(payload))}` : ''),
      error instanceof Error ? error.stack : String(error),
    );
    await new Promise((resolve) => setTimeout(resolve, wait));
    channel.nack(message, false, true);
    return false;
  }
}
