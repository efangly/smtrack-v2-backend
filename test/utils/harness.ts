import { execFile } from 'node:child_process';
import { join } from 'node:path';
import { promisify } from 'node:util';
import { gzipSync } from 'node:zlib';
import {
  DeleteObjectCommand,
  HeadObjectCommand,
  PutObjectCommand,
  S3Client,
} from '@aws-sdk/client-s3';
import { PrismaPg } from '@prisma/adapter-pg';
import * as amqplib from 'amqplib';
import Redis from 'ioredis';
import { connectAsync, MqttClient } from 'mqtt';
import request from 'supertest';
import { PrismaClient } from '../../src/generated/prisma/client';
import { bearerDevice } from './auth';
import { BASE_URL, REPO_ROOT } from './env';

export { BASE_URL };

/** global prefix ของ API — ทุก URL ในเทสต้องผ่าน prefix นี้ */
export const API_PREFIX = '/log';

/**
 * ฐานข้อมูลของ stack ทดสอบ ใช้ seed และตรวจผลเท่านั้น
 * (ฝั่ง harness ยังใช้ Prisma ต่อได้ แม้ server ที่ทดสอบจะไม่ใช่ NestJS)
 */
export type Db = PrismaClient;

export function createDb(): Db {
  return new PrismaClient({
    adapter: new PrismaPg({ connectionString: process.env.DATABASE_URL }),
  });
}

/** แกะ payload ออกจาก envelope { success, message, data, timestamp, statusCode } */
export function unwrap<T = any>(body: { data: T }): T {
  return body.data;
}

export async function waitFor(
  condition: () => Promise<boolean> | boolean,
  { retries = 100, intervalMs = 50 }: { retries?: number; intervalMs?: number } = {},
): Promise<void> {
  for (let i = 0; i < retries; i++) {
    if (await condition()) return;
    await new Promise((resolve) => setTimeout(resolve, intervalMs));
  }
}

export const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

/** ล้าง cache ของ server — ใช้เมื่อเทสแก้ DB ตรง ๆ ข้าม API */
export async function flushCache(): Promise<void> {
  const redis = new Redis(process.env.REDIS_URL!);
  await redis.flushdb();
  redis.disconnect();
}

/**
 * ingest ผ่าน HTTP ซึ่งเดินผ่าน business logic เดียวกับ MQTT/RabbitMQ
 * `sendTime` ที่รับเป็นเวลา UTC จริง — แปลงเป็นเวลาไทยก่อนส่ง เพราะ server ตีความตัวเลข
 * นาฬิกาจากอุปกรณ์เป็น +07:00 เสมอ
 */
export async function ingest(dto: { serial: string; sendTime?: string } & Record<string, unknown>) {
  const sendTime =
    dto.sendTime && new Date(Date.parse(dto.sendTime) + 7 * 3_600_000).toISOString().slice(0, -1);
  const res = await request(BASE_URL)
    .post(`${API_PREFIX}/logday`)
    .set('Authorization', bearerDevice(dto.serial))
    .send({ ...dto, sendTime })
    .expect(201);
  return unwrap(res.body);
}

/** ส่ง event เข้าคิวในรูปแบบที่ NestJS RMQ transport ใช้: {"pattern","data"} */
export async function publishRmq(queue: string, pattern: string, data: unknown): Promise<void> {
  const connection = await amqplib.connect(process.env.RABBITMQ_URL!);
  const channel = await connection.createConfirmChannel();
  channel.sendToQueue(queue, Buffer.from(JSON.stringify({ pattern, data })));
  await channel.waitForConfirms();
  await connection.close();
}

export async function queueDepth(queue: string): Promise<number> {
  const connection = await amqplib.connect(process.env.RABBITMQ_URL!);
  const channel = await connection.createChannel();
  const { messageCount } = await channel.checkQueue(queue);
  await connection.close();
  return messageCount;
}

export interface Recorder<T> {
  readonly messages: T[];
  clear(): void;
  close(): Promise<void>;
}

/** ดักข้อความ MQTT ที่ server publish ออกมา */
export async function recordMqtt(
  filter: string,
): Promise<Recorder<{ topic: string; payload: any }>> {
  const client: MqttClient = await connectAsync(process.env.MQTT_BROKER_URL!);
  const messages: { topic: string; payload: any }[] = [];
  client.on('message', (topic, payload) =>
    messages.push({ topic, payload: JSON.parse(payload.toString()) }),
  );
  await client.subscribeAsync(filter, { qos: 1 });
  return {
    messages,
    clear: () => messages.splice(0),
    close: async () => {
      await client.endAsync();
    },
  };
}

/** consume คิว fcm-push แทน FCM service — ล้างของค้างก่อนเริ่ม */
export async function recordFcm(): Promise<Recorder<{ pattern: string; data: any }>> {
  const queue = process.env.RABBITMQ_FCM_QUEUE!;
  const connection = await amqplib.connect(process.env.RABBITMQ_URL!);
  const channel = await connection.createChannel();
  await channel.assertQueue(queue, { durable: true });
  await channel.purgeQueue(queue);
  const messages: { pattern: string; data: any }[] = [];
  await channel.consume(queue, (message) => {
    if (!message) return;
    messages.push(JSON.parse(message.content.toString()));
    channel.ack(message);
  });
  return {
    messages,
    clear: () => messages.splice(0),
    close: () => connection.close(),
  };
}

/** ชื่อ object ของ archive ตาราง log_days — เป็นสัญญากับไฟล์ที่มีอยู่แล้ว ห้ามเปลี่ยน */
export const archiveObjectKey = (month: string) =>
  `log-days/${month.slice(0, 4)}/${month.slice(5)}/log-days-${month}.csv.gz`;
export const metaObjectKey = (month: string) =>
  archiveObjectKey(month).replace(/\.csv\.gz$/, '.meta.json');

/** object storage ของ archive */
export function createArchiveStore() {
  const Bucket = process.env.ARCHIVE_S3_BUCKET!;
  const s3 = new S3Client({
    endpoint: process.env.ARCHIVE_S3_ENDPOINT,
    region: process.env.ARCHIVE_S3_REGION,
    forcePathStyle: true,
    credentials: {
      accessKeyId: process.env.ARCHIVE_S3_ACCESS_KEY!,
      secretAccessKey: process.env.ARCHIVE_S3_SECRET_KEY!,
    },
  });
  return {
    exists: (Key: string): Promise<boolean> =>
      s3
        .send(new HeadObjectCommand({ Bucket, Key }))
        .then(() => true)
        .catch(() => false),
    delete: async (Key: string) => {
      await s3.send(new DeleteObjectCommand({ Bucket, Key }));
    },
    putCsvGzip: async (Key: string, csv: string) => {
      await s3.send(new PutObjectCommand({ Bucket, Key, Body: gzipSync(Buffer.from(csv)) }));
    },
    putJson: async (Key: string, value: unknown) => {
      await s3.send(new PutObjectCommand({ Bucket, Key, Body: JSON.stringify(value) }));
    },
    close: () => s3.destroy(),
  };
}

const run = promisify(execFile);

/**
 * รัน CLI archive-job ของ server ที่ทดสอบ — ตั้ง ARCHIVE_JOB_CMD เมื่อไม่ใช่ NestJS
 * คืน output และ exit code (ไม่ throw เมื่อ exit ≠ 0)
 */
export async function archiveJob(...args: string[]): Promise<{ code: number; output: string }> {
  const command = process.env.ARCHIVE_JOB_CMD ?? `node ${join(REPO_ROOT, 'dist/cli/archive-job')}`;
  const [file, ...base] = command.split(' ');
  try {
    const { stdout, stderr } = await run(file, [...base, ...args], {
      cwd: join(REPO_ROOT, 'test'),
      env: { ...process.env, LOG_LEVEL: 'info' },
    });
    return { code: 0, output: stdout + stderr };
  } catch (err) {
    const failed = err as { code: number; stdout: string; stderr: string };
    return { code: failed.code, output: failed.stdout + failed.stderr };
  }
}
