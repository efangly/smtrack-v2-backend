import { ChildProcess, execSync, spawn } from 'node:child_process';
import { closeSync, mkdtempSync, openSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { CreateBucketCommand, S3Client } from '@aws-sdk/client-s3';
import Redis from 'ioredis';
import { BASE_URL, loadContractEnv, REPO_ROOT, SERVER_PORT } from './env';

declare global {
  var contractServer: ChildProcess | undefined;
}

/**
 * เตรียม stack แล้วเปิด server ที่จะทดสอบหนึ่งตัวสำหรับทุกไฟล์
 *   SERVER_CMD  คำสั่งเปิด server (ค่าเริ่มต้น NestJS ที่ build แล้ว)
 *   BASE_URL    ถ้าตั้งไว้ จะใช้ server ที่เปิดอยู่แล้ว ไม่เปิดเอง
 */
export default async function globalSetup(): Promise<void> {
  const env = loadContractEnv();

  execSync('npx prisma migrate deploy', { cwd: REPO_ROOT, stdio: 'ignore', env: process.env });

  const s3 = new S3Client({
    endpoint: env.ARCHIVE_S3_ENDPOINT,
    region: env.ARCHIVE_S3_REGION,
    forcePathStyle: true,
    credentials: {
      accessKeyId: env.ARCHIVE_S3_ACCESS_KEY,
      secretAccessKey: env.ARCHIVE_S3_SECRET_KEY,
    },
  });
  for (const Bucket of [env.ARCHIVE_S3_BUCKET, env.DEVICE_S3_BUCKET, env.FIRMWARE_S3_BUCKET]) {
    await s3.send(new CreateBucketCommand({ Bucket })).catch((err: Error) => {
      if (!/BucketAlready/.test(err.name)) throw err;
    });
  }
  s3.destroy();

  const redis = new Redis(env.REDIS_URL);
  await redis.flushdb();
  redis.disconnect();

  if (process.env.BASE_URL) return;

  const command = process.env.SERVER_CMD ?? `node ${join(REPO_ROOT, 'dist/main')}`;
  const log = openSync(join(REPO_ROOT, 'test/blackbox/server.log'), 'w');
  // cwd ว่าง เพื่อไม่ให้ server โหลด .env ของ dev เข้าไปเติมตัวแปรที่เราไม่ได้ตั้ง
  const server = spawn('sh', ['-c', `exec ${command}`], {
    cwd: mkdtempSync(join(tmpdir(), 'contract-')),
    env: { PATH: process.env.PATH, HOME: process.env.HOME, ...env, PORT: `${SERVER_PORT}` },
    stdio: ['ignore', log, log],
  });
  closeSync(log);
  globalThis.contractServer = server;

  for (let i = 0; i < 120; i++) {
    if (server.exitCode !== null) break;
    const up = await fetch(`${BASE_URL}/log/health`)
      .then((res) => res.ok)
      .catch(() => false);
    if (up) return;
    await new Promise((resolve) => setTimeout(resolve, 500));
  }
  server.kill();
  throw new Error('server ไม่พร้อม ดู test/blackbox/server.log');
}
