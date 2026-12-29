/**
 * Load and reconnect check of the ingest path, against the contract test stack.
 *
 *   npm run test:stack:up
 *   SERVER_CMD="$PWD/go/bin/server" node test/load/ingest.js [--messages=5000] [--restart-brokers]
 *
 * SERVER_CMD="node $PWD/dist/main" measures NestJS the same way. The database is
 * created anew as `load` and every connection is local: nothing is read from .env.
 */
const { spawn, execFileSync } = require('node:child_process');
const { readFileSync, createWriteStream } = require('node:fs');
const { join } = require('node:path');
const { parseEnv } = require('node:util');
const { Client } = require('pg');
const mqtt = require('mqtt');
const amqp = require('amqplib');

const root = join(__dirname, '..', '..');
const test = parseEnv(readFileSync(join(root, 'test/blackbox/test.env'), 'utf8'));
const env = {
  PATH: process.env.PATH,
  HOME: process.env.HOME,
  ...test,
  DATABASE_URL: test.DATABASE_URL.replace(/\/contract$/, '/load'),
  PORT: '3999',
  MQTT_SHARED_GROUP: 'load',
  LOG_LEVEL: 'error',
};
const args = process.argv.slice(2);
const total = Number(args.find((a) => a.startsWith('--messages='))?.split('=')[1] ?? 5000);
const restart = args.includes('--restart-brokers');
const DEVICES = 50;

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const docker = (...a) => execFileSync('docker', a, { stdio: ['ignore', 'pipe', 'pipe'] }).toString();
const psql = (sql) =>
  docker('exec', 'smtrack-contract-db-1', 'psql', '-U', 'postgres', '-v', 'ON_ERROR_STOP=1', '-c', sql);

async function until(what, fn, seconds = 120) {
  const end = Date.now() + seconds * 1000;
  for (;;) {
    if (await fn().catch(() => false)) return;
    if (Date.now() > end) throw new Error(`timed out: ${what}`);
    await sleep(200);
  }
}

let sent = 0;
function payload() {
  const n = sent++;
  return {
    serial: `LOAD-${n % DEVICES}`,
    temp: 4 + (n % 10) / 10,
    humidity: 50,
    sendTime: new Date(Date.now() - 3600_000 + n).toISOString(),
  };
}

async function viaMqtt(count) {
  const client = await mqtt.connectAsync(env.MQTT_BROKER_URL);
  let next = 0;
  const worker = async () => {
    while (next++ < count) {
      const p = payload();
      await client.publishAsync(`devices/${p.serial}/log`, JSON.stringify(p), { qos: 1 });
    }
  };
  await Promise.all(Array.from({ length: 50 }, worker));
  await client.endAsync();
}

async function viaRabbit(count) {
  const conn = await amqp.connect(env.RABBITMQ_URL);
  const channel = await conn.createConfirmChannel();
  for (let i = 0; i < count; i++) {
    const body = { pattern: 'device-log', data: payload() };
    channel.sendToQueue(env.RABBITMQ_LOG_QUEUE, Buffer.from(JSON.stringify(body)), { persistent: true });
  }
  await channel.waitForConfirms();
  await conn.close();
}

async function measure(db, name, publish, count) {
  const before = sent;
  const started = Date.now();
  await publish(count);
  const published = (Date.now() - started) / 1000;
  let stored = 0;
  await until(
    name,
    async () => {
      stored = (await db.query('SELECT count(*)::int AS n FROM log_days')).rows[0].n;
      return stored >= sent;
    },
    180,
  ).catch(() => {
    throw new Error(`${name}: ${sent - stored} of ${count} messages lost (published in ${published.toFixed(1)}s)`);
  });
  const seconds = (Date.now() - started) / 1000;
  console.log(
    `${name}: ${sent - before} messages, published in ${published.toFixed(1)}s, stored in ${seconds.toFixed(1)}s = ${Math.round(count / seconds)}/s`,
  );
}

(async () => {
  if (!process.env.SERVER_CMD) throw new Error('SERVER_CMD is required');
  psql('DROP DATABASE IF EXISTS load WITH (FORCE)');
  psql('CREATE DATABASE load');
  // Cached ids from an earlier run point at rows that no longer exist.
  docker('exec', 'smtrack-contract-redis-1', 'redis-cli', 'FLUSHALL');
  execFileSync('npx', ['prisma', 'migrate', 'deploy'], { cwd: root, env, stdio: 'ignore' });
  const db = new Client({ connectionString: env.DATABASE_URL });
  await db.connect();
  await db.query(`
    INSERT INTO hardware(id,serial,firmware,create_at,update_at)
      SELECT 'h'||i,'LOAD-'||i,'1',now(),now() FROM generate_series(0,${DEVICES - 1}) i;
    INSERT INTO devices(id,serial,tenant_id,department_id,static_name,status,seq,create_at,update_at)
      SELECT 'd'||i,'LOAD-'||i,'t','OPD','Load '||i,true,i,now(),now() FROM generate_series(0,${DEVICES - 1}) i;
    INSERT INTO device_assignments(id,device_id,serial,started_at)
      SELECT 'a'||i,'d'||i,'LOAD-'||i,now() - interval '1 day' FROM generate_series(0,${DEVICES - 1}) i;`);

  const [command, ...rest] = process.env.SERVER_CMD.split(' ');
  const log = createWriteStream(join(__dirname, 'server.log'));
  const server = spawn(command, rest, { cwd: __dirname, env });
  server.stdout.pipe(log);
  server.stderr.pipe(log);
  try {
    await until('health', async () => (await fetch('http://127.0.0.1:3999/log/health')).ok, 60);
    await sleep(2000); // subscriptions
    await measure(db, 'mqtt', viaMqtt, total);
    await measure(db, 'rabbitmq', viaRabbit, total);

    if (restart) {
      for (const [broker, publish] of [
        ['mqtt', viaMqtt],
        ['rabbitmq', viaRabbit],
      ]) {
        docker('restart', `smtrack-contract-${broker}-1`);
        await until(`${broker} healthy`, async () =>
          /healthy|running/.test(
            docker('inspect', '-f', '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}', `smtrack-contract-${broker}-1`).replace('unhealthy', ''),
          ),
        );
        await sleep(12000); // reconnect backoff
        if (server.exitCode !== null) throw new Error(`server exited after ${broker} restart`);
        await measure(db, `after ${broker} restart`, publish, 200);
      }
    }
    console.log('OK: no message lost');
  } finally {
    server.kill('SIGTERM');
    await db.end();
  }
})().catch((err) => {
  console.error(err.message);
  process.exit(1);
});
