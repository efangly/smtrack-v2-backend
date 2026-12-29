/**
 * The side-by-side arrangement of the switch: the Go server takes devices' data,
 * NestJS as APP_ROLE=legacy-worker takes only the legacy sync queue, and what
 * the worker writes shows through the Go API at once (shared Redis keys).
 *
 *   npm run test:stack:up && npm run build && (cd go && go build -o bin/server ./cmd/server)
 *   node test/load/pair.js
 */
const assert = require('node:assert/strict');
const { spawn, execFileSync } = require('node:child_process');
const { createHmac } = require('node:crypto');
const { readFileSync, createWriteStream } = require('node:fs');
const { join } = require('node:path');
const { parseEnv } = require('node:util');
const amqp = require('amqplib');

const root = join(__dirname, '..', '..');
const test = parseEnv(readFileSync(join(root, 'test/blackbox/test.env'), 'utf8'));
const env = {
  PATH: process.env.PATH,
  HOME: process.env.HOME,
  ...test,
  DATABASE_URL: test.DATABASE_URL.replace(/\/contract$/, '/pair'),
  LOG_LEVEL: 'info',
};
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const docker = (...a) => execFileSync('docker', a).toString();
const psql = (sql) =>
  docker('exec', 'smtrack-contract-db-1', 'psql', '-U', 'postgres', '-v', 'ON_ERROR_STOP=1', '-c', sql);

async function until(what, fn) {
  const end = Date.now() + 30_000;
  while (!(await fn().catch(() => false))) {
    if (Date.now() > end) throw new Error(`timed out: ${what}`);
    await sleep(200);
  }
}

const b64 = (v) => Buffer.from(JSON.stringify(v)).toString('base64url');
function token() {
  const body = `${b64({ alg: 'HS256', typ: 'JWT' })}.${b64({
    id: 'u', name: 'u', role: 'SUPER', tenantId: 't', departmentIds: [], products: ['smtrack'],
    typ: 'access', exp: Math.floor(Date.now() / 1000) + 600,
  })}`;
  return `${body}.${createHmac('sha256', env.JWT_SECRET).update(body).digest('base64url')}`;
}

const processes = [];
function start(name, command, args, port, extra = {}) {
  const child = spawn(command, args, { cwd: __dirname, env: { ...env, PORT: port, ...extra } });
  const log = createWriteStream(join(__dirname, 'server.log'), { flags: name === 'go' ? 'w' : 'a' });
  child.stdout.pipe(log);
  child.stderr.pipe(log);
  processes.push(child);
  return until(`${name} health`, async () => (await fetch(`http://127.0.0.1:${port}/log/health`)).ok);
}

(async () => {
  psql('DROP DATABASE IF EXISTS pair WITH (FORCE)');
  psql('CREATE DATABASE pair');
  docker('exec', 'smtrack-contract-redis-1', 'redis-cli', 'FLUSHALL');
  execFileSync('npx', ['prisma', 'migrate', 'deploy'], { cwd: root, env, stdio: 'ignore' });
  for (const q of ['log_queue', 'device_online_queue', 'legacy_sync_queue', 'legacy_sync_dlq']) {
    try {
      docker('exec', 'smtrack-contract-rabbitmq-1', 'rabbitmqctl', 'delete_queue', q);
    } catch {
      // not there yet
    }
  }
  execFileSync('node', [join(root, 'dist/cli/legacy-sync-setup')], { cwd: __dirname, env, stdio: 'ignore' });

  await start('go', join(root, 'go/bin/server'), [], '3999');
  await start('worker', 'node', [join(root, 'dist/main')], '3998', { APP_ROLE: 'legacy-worker' });
  await sleep(2000);

  const consumers = () =>
    Object.fromEntries(
      docker('exec', 'smtrack-contract-rabbitmq-1', 'rabbitmqctl', '-q', '--no-table-headers', 'list_queues', 'name', 'consumers')
        .trim().split('\n').map((l) => l.split(/\s+/)).map(([n, c]) => [n, Number(c)]),
    );
  const got = consumers();
  console.log('consumers', got);
  assert.equal(got.log_queue, 1, 'only Go takes log_queue');
  assert.equal(got.device_online_queue, 1, 'only Go takes device_online_queue');
  assert.equal(got.legacy_sync_queue, 1, 'the worker takes the legacy queue');

  const api = async (path) => {
    const res = await fetch(`http://127.0.0.1:3999/log${path}`, { headers: { authorization: `Bearer ${token()}` } });
    return { status: res.status, body: await res.json() };
  };
  const conn = await amqp.connect(env.RABBITMQ_URL);
  const channel = await conn.createConfirmChannel();
  const sync = async (name, at) => {
    const data = {
      id: 'BOX-1', deviceId: 'pos-1', staticName: 'PAIR-1', hospital: 't', ward: 'OPD', name, status: true,
      seq: 1, firmware: '1.0.0', online: false, createAt: '2026-01-01T00:00:00.000Z', updateAt: at,
    };
    const pattern = 'legacy.device.upserted';
    channel.publish('legacy.sync', pattern, Buffer.from(JSON.stringify({ pattern, data })));
    await channel.waitForConfirms();
  };

  await sync('first name', '2026-01-02T00:00:00.000Z');
  const one = async () => (await api('/devices/BOX-1')).body.data?.name;
  const listed = async () => JSON.stringify((await api('/devices')).body);
  await until('device visible in Go', async () => (await one()) === 'first name'); // fills the one-device cache
  await until('device listed', async () => (await listed()).includes('first name')); // fills the list cache
  await sync('second name', '2026-01-03T00:00:00.000Z');
  await until('rename visible in Go', async () => (await one()) === 'second name');
  await until('list cache dropped', async () => (await listed()).includes('second name'));
  await conn.close();
  console.log('OK: the worker syncs, Go serves it, nobody shares a device queue');
})()
  .then(() => processes.forEach((p) => p.kill('SIGTERM')))
  .catch((err) => {
    console.error(err.message);
    processes.forEach((p) => p.kill('SIGTERM'));
    process.exit(1);
  });
