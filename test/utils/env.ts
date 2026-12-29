import { readFileSync } from 'node:fs';
import { join } from 'node:path';

export const REPO_ROOT = join(__dirname, '..', '..');

/** ตัวแปรที่ต้องชี้เครื่องนี้เท่านั้น — เทสลบข้อมูลใน DB, queue และ bucket */
const LOCAL_ONLY = [
  'DATABASE_URL',
  'MQTT_BROKER_URL',
  'REDIS_URL',
  'RABBITMQ_URL',
  'ARCHIVE_S3_ENDPOINT',
];

/** ค่าใน test/blackbox/test.env ชนะ env ของ shell เสมอ */
export function loadContractEnv(): Record<string, string> {
  const env: Record<string, string> = {};
  const file = readFileSync(join(REPO_ROOT, 'test/blackbox/test.env'), 'utf8');
  for (const line of file.split('\n')) {
    const match = /^([A-Z0-9_]+)=(.*)$/.exec(line.trim());
    if (match) env[match[1]] = match[2];
  }
  for (const name of LOCAL_ONLY) {
    const host = new URL(env[name]).hostname;
    if (host !== '127.0.0.1' && host !== 'localhost') {
      throw new Error(`${name} ต้องชี้ 127.0.0.1 เท่านั้น (ได้ ${host})`);
    }
  }
  Object.assign(process.env, env);
  return env;
}

export const SERVER_PORT = 3999;
export const BASE_URL = process.env.BASE_URL ?? `http://127.0.0.1:${SERVER_PORT}`;
