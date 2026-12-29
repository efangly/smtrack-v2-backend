import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import request from 'supertest';
import { bearerDevice, bearerUser } from './utils/auth';
import { REPO_ROOT } from './utils/env';
import {
  API_PREFIX,
  BASE_URL,
  createDb,
  Db,
  flushCache,
  ingest,
  recordFcm,
  recordMqtt,
  sleep,
  waitFor,
} from './utils/harness';

/**
 * Golden response ของทุก endpoint — บันทึกจาก NestJS แล้ว server ตัวใหม่ต้องตอบเหมือนกัน
 * (status, header ที่ client ใช้ และ body ทุก field รวมความต่างระหว่าง null กับไม่มี field)
 *
 * ล้างทุกตารางก่อนเริ่ม จึงรันได้เฉพาะกับ DB ของ stack ทดสอบ (utils/env บังคับว่าเป็นเครื่องนี้)
 * ห้ามรันด้วย -u กับ server อื่นที่ไม่ใช่ตัวอ้างอิง
 */
const SERIAL = 'GOLD-BOX-1';
const SERIAL_B = 'GOLD-BOX-2';
const SPARE = 'GOLD-BOX-3';
const FRIDGE = 'GOLD-Fridge-1';
const FRIDGE_B = 'GOLD-Fridge-2';
const DEVICE_ID = 'gold-device-1';
const DEVICE_B_ID = 'gold-device-2';

const ROUTES: string[] = JSON.parse(
  readFileSync(join(REPO_ROOT, 'test/blackbox/routes.json'), 'utf8'),
);

const UUID = /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/g;
/** รูปแบบเวลาใน JSON ที่ client รับอยู่ — รูปแบบอื่นจะไม่ถูกแทนและทำให้ snapshot ไม่ตรง */
const ISO_MS = /\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z/g;
/** ค่าที่ขึ้นกับการบีบอัดของแต่ละภาษา */
const VOLATILE_KEYS = new Set(['sizeBytes', 'sha256']);

/** เลข <idN> นับใหม่ทุกครั้งที่เทียบ — ข้อหนึ่งตกแล้วข้ออื่นต้องไม่ตกตาม */
const normalize = (value: unknown): unknown => replace(value, '', new Map<string, string>());

const replace = (value: unknown, key: string, ids: Map<string, string>): unknown => {
  if (VOLATILE_KEYS.has(key) && value != null) return `<${key}>`;
  if (Array.isArray(value)) return value.map((item) => replace(item, '', ids));
  if (value && typeof value === 'object') {
    return Object.fromEntries(
      Object.entries(value)
        // ลำดับ key ไม่ใช่สัญญาของ API แต่เลข <idN> ขึ้นกับลำดับที่เจอ
        .sort(([a], [b]) => a.localeCompare(b))
        .map(([k, v]) => [k, replace(v, k, ids)]),
    );
  }
  if (typeof value !== 'string') return value;
  return value.replace(ISO_MS, '<time>').replace(UUID, (id) => {
    if (!ids.has(id)) ids.set(id, `<id${ids.size + 1}>`);
    return ids.get(id)!;
  });
};

const hit = new Set<string>();
const track = (method: string, path: string) => {
  const actual = path.split('?')[0].split('/');
  // route ที่ตรงตัวอักษรมากที่สุดชนะ เช่น /firmware/latest เหนือ /firmware/{id}
  const [match] = ROUTES.filter((route) => route.startsWith(`${method} `))
    .map((route) => route.split(' ')[1].split('/'))
    .filter(
      (parts) =>
        parts.length === actual.length &&
        parts.every((part, i) => part.startsWith('{') || part === actual[i]),
    )
    .sort((a, b) => a.filter((p) => p[0] === '{').length - b.filter((p) => p[0] === '{').length);
  if (match) hit.add(`${method} ${match.join('/')}`);
};

type Method = 'get' | 'post' | 'put' | 'patch' | 'delete';

interface Options {
  auth?: string | null;
  body?: object;
  fields?: Record<string, string>;
  file?: { field: string; name: string; content: Buffer };
}

async function call(method: Method, path: string, options: Options = {}) {
  const url = `${API_PREFIX}${path}`;
  track(method.toUpperCase(), url);
  const req = request(BASE_URL)[method](url);
  const auth = options.auth === undefined ? bearerUser() : options.auth;
  if (auth) req.set('Authorization', auth);
  if (options.body) req.send(options.body);
  for (const [k, v] of Object.entries(options.fields ?? {})) req.field(k, v);
  if (options.file) req.attach(options.file.field, options.file.content, options.file.name);
  return req;
}

/** ยิงแล้วบันทึก/เทียบ snapshot — คืน body ดิบไว้ใช้ต่อ */
async function shot(name: string, method: Method, path: string, options: Options = {}) {
  const res = await call(method, path, options);
  const headers = Object.fromEntries(
    ['content-type', 'retry-after', 'content-disposition']
      .filter((h) => res.headers[h])
      .map((h) => [h, res.headers[h]]),
  );
  const body = Buffer.isBuffer(res.body) ? res.body.toString() : res.body;
  expect(normalize({ status: res.status, headers, body })).toMatchSnapshot(name);
  return res.body;
}

describe('Golden responses (contract)', () => {
  let db: Db;
  let mqtt: Awaited<ReturnType<typeof recordMqtt>>;
  let fcm: Awaited<ReturnType<typeof recordFcm>>;

  /** เวลาของเมื่อวาน — อยู่ใน hot window เสมอ และไม่คร่อมเที่ยงคืน */
  const yesterday = (hour: number, minute = 0) => {
    const d = new Date(Date.now() - 86_400_000);
    d.setUTCHours(hour, minute, 0, 0);
    return d.toISOString();
  };
  const day = () => yesterday(0).slice(0, 10);

  beforeAll(async () => {
    db = createDb();
    const tables = await db.$queryRawUnsafe<{ tablename: string }[]>(
      `SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tablename <> '_prisma_migrations'`,
    );
    await db.$executeRawUnsafe(
      `TRUNCATE ${tables.map((t) => `"${t.tablename}"`).join(', ')} RESTART IDENTITY CASCADE`,
    );
    await flushCache();

    const createdAt = new Date('2026-01-01T00:00:00.000Z');
    for (const [serial, id, name, departmentId, seq] of [
      [SERIAL, DEVICE_ID, FRIDGE, 'OPD', 1],
      [SERIAL_B, DEVICE_B_ID, FRIDGE_B, 'ICU', 2],
    ] as const) {
      await db.hardware.create({ data: { serial, createAt: createdAt, updateAt: createdAt } });
      await db.devices.create({
        data: {
          id,
          serial,
          staticName: name,
          name,
          tenantId: 'e2e-tenant',
          departmentId,
          seq,
          status: true,
          createAt: createdAt,
          updateAt: createdAt,
        },
      });
      await db.deviceAssignments.create({
        data: { id: `gold-assign-${seq}`, deviceId: id, serial, startedAt: createdAt },
      });
    }
    await db.hardware.create({ data: { serial: SPARE } });

    mqtt = await recordMqtt('notification/#');
    fcm = await recordFcm();
  });

  afterAll(async () => {
    await mqtt?.close();
    await fcm?.close();
    await db?.$disconnect();
  });

  it('probe และ config', async () => {
    const probe = await shot('probe create', 'post', `/devices/${DEVICE_ID}/probes`, {
      body: { name: 'P1', channel: '1', tempMin: 2, tempMax: 8, unknownField: 1 },
    });
    const id = probe.data.id;
    await shot('probe duplicate channel', 'post', `/devices/${DEVICE_ID}/probes`, {
      body: { channel: '1' },
    });
    await shot('probe invalid', 'post', `/devices/${DEVICE_ID}/probes`, {
      body: { tempMin: 'cold' },
    });
    await shot('probe list', 'get', `/devices/${DEVICE_ID}/probes`);
    await shot('probe one', 'get', `/probes/${id}`);
    await shot('probe update', 'put', `/probes/${id}`, { body: { tempMax: 9 } });
    await shot('probe missing', 'get', '/probes/nope');

    await shot('config create', 'post', `/devices/${DEVICE_ID}/config`, {
      body: { ssid: 'gold', dhcp: false, ip: '10.0.0.1' },
    });
    await shot('config get', 'get', `/devices/${DEVICE_ID}/config`);
    await shot('config update', 'put', `/devices/${DEVICE_ID}/config`, {
      body: { ip: '10.0.0.2' },
    });
  });

  it('telemetry, logday และ graph', async () => {
    for (const minute of [0, 10, 20]) {
      await ingest({
        serial: SERIAL,
        probe: '1',
        temp: 4 + minute / 10,
        sendTime: yesterday(5, minute),
      });
    }
    await ingest({
      serial: SERIAL_B,
      probe: '1',
      temp: 6,
      sendTime: new Date(Date.now() - 300_000).toISOString(),
    });

    const device = { auth: bearerDevice(SERIAL) };
    const sent = await shot('logday ingest', 'post', '/logday', {
      ...device,
      body: { temp: 5, humidity: 50, sendTime: `${day()}T12:30:00` },
    });
    await shot('logday ingest array', 'post', '/logday', {
      ...device,
      body: [{ temp: 5.5, sendTime: `${day()}T12:40:00` }],
    });
    await shot('logday ingest invalid', 'post', '/logday', { ...device, body: { temp: 'hot' } });
    await shot('logday ingest user token', 'post', '/logday', { body: { temp: 1 } });
    await shot('logday update', 'put', `/logday/${sent.data.id}`, { body: { temp: 7 } });
    await shot('logday update missing', 'put', '/logday/nope', { body: { temp: 7 } });
    await shot('logday delete', 'delete', `/logday/${sent.data.id}`);

    await shot('telemetry list', 'get', `/telemetry?serial=${SERIAL}&limit=2`);
    await shot('telemetry conflicting ids', 'get', `/telemetry?serial=${SERIAL}&deviceId=x`);
    await shot('telemetry no token', 'get', '/telemetry', { auth: null });
    await shot('telemetry bad limit', 'get', '/telemetry?limit=0');
    await shot('logday summary', 'get', `/logday/${SERIAL}`);
    await shot(
      'graph custom',
      'get',
      `/graph/${FRIDGE}?range=custom&from=${day()}T00:00:00.000Z&to=${day()}T23:59:59.000Z`,
    );
    await shot('graph other tenant', 'get', `/graph/${FRIDGE}`, {
      auth: bearerUser({ role: 'ADMIN', tenantId: 'other' }),
    });
    await shot('device probe telemetry', 'get', `/devices/${DEVICE_ID}/probes/telemetry`);
  });

  it('notification', async () => {
    mqtt.clear();
    fcm.clear();
    const created = await shot('notification create', 'post', '/notifications', {
      auth: bearerDevice(SERIAL),
      body: { serial: SERIAL, message: 'PROBE1/TEMP/OVER', detail: 'temp high', probe: '1' },
    });
    const id = created.data.id;
    await waitFor(() => mqtt.messages.length > 0 && fcm.messages.length > 0);
    expect(normalize(mqtt.messages)).toMatchSnapshot('notification mqtt message');
    expect(normalize(fcm.messages)).toMatchSnapshot('notification fcm message');

    await shot('notification invalid', 'post', '/notifications', {
      auth: bearerDevice(SERIAL),
      body: { serial: SERIAL },
    });
    await shot('notification list', 'get', '/notifications');
    await shot('notification by serial', 'get', `/notifications/${SERIAL}`);
    await shot('notification unread', 'get', '/notifications/unread-count');
    await shot('notification dashboard', 'get', '/notifications/dashboard/count');
    await shot('mobile home', 'get', '/mobile');
    await shot('mobile department', 'get', '/mobile/department/OPD');
    await shot('mobile graph', 'get', `/mobile/device/${SERIAL_B}/graph`);
    await shot('notification read', 'patch', `/notifications/${id}/read`);
    await shot('notification read all', 'post', '/notifications/read-all');
    await shot('notification update', 'put', `/notifications/${id}`, { body: { detail: 'edit' } });
    await shot('notification delete', 'delete', `/notifications/${id}`);
    await shot('notification delete again', 'delete', `/notifications/${id}`);
  });

  it('adjust (ไม่มี token)', async () => {
    const open = { auth: null };
    await shot('adjust snapshot', 'get', `/adjust/${SERIAL}`, open);
    await shot('adjust unknown serial', 'get', '/adjust/NOPE', open);
    await shot('adjust device', 'patch', `/adjust/${SERIAL}`, { ...open, body: { remark: 'r' } });
    await shot('adjust probe', 'put', `/adjust/${SERIAL}/probe/1`, {
      ...open,
      body: { tempAdj: 0.5 },
    });
    await shot('adjust config', 'patch', `/adjust/${SERIAL}/config`, {
      ...open,
      body: { ssid: 'adj' },
    });
  });

  it('device', async () => {
    const created = await shot('device create', 'post', '/devices', {
      body: {
        serial: 'GOLD-BOX-9',
        tenantId: 'e2e-tenant',
        departmentId: 'OPD',
        staticName: 'GOLD-Fridge-9',
        status: true,
        seq: 9,
        firmware: '1.0.0',
      },
    });
    await shot('device create with picture', 'post', '/devices', {
      fields: {
        serial: 'GOLD-BOX-8',
        tenantId: 'e2e-tenant',
        departmentId: 'ICU',
        staticName: 'GOLD-Fridge-8',
        status: 'true',
        seq: '8',
        firmware: '1.0.0',
      },
      file: {
        field: 'positionPic',
        name: 'p.png',
        content: Buffer.from('89504e470d0a1a0a0000000d4948445200000001000000010806000000', 'hex'),
      },
    });
    await shot('device create invalid', 'post', '/devices', { body: {} });
    await sleep(300);
    await shot('device list', 'get', '/devices?limit=10');
    await shot('device list filtered', 'get', '/devices?departmentId=ICU&search=GOLD');
    await shot('device list scoped user', 'get', '/devices', {
      auth: bearerUser({ role: 'USER', departmentIds: ['OPD'] }),
    });
    await shot('device by serial', 'get', `/devices/${SERIAL}`);
    await shot('device by name', 'get', `/devices/by-name/${FRIDGE}`);
    await shot('device missing', 'get', '/devices/NOPE');
    // `{id}` ของ route นี้คือ serial ของกล่อง
    await shot('device update', 'put', `/devices/${created.data.serial}`, {
      body: { name: 'renamed' },
    });
    await shot('device swap', 'post', `/devices/by-name/${FRIDGE}/swap`, {
      body: { serial: SPARE, reason: 'broken' },
    });
    await shot('device assignments', 'get', `/devices/by-name/${FRIDGE}/assignments`);
    await sleep(500);
    await shot('device audit', 'get', `/devices/by-name/${FRIDGE}/audit`);
  });

  it('repair และ warranty', async () => {
    const repair = await shot('repair create', 'post', '/repairs', {
      body: { serial: SERIAL, devName: 'box', detail: 'broken' },
    });
    await shot('repair unknown serial', 'post', '/repairs', { body: { serial: 'NOPE' } });
    await shot('repair list', 'get', '/repairs');
    await shot('repair by serial', 'get', `/repairs/by-serial/${SERIAL}`);
    await shot('repair one', 'get', `/repairs/${repair.data.id}`);
    await shot('repair update', 'put', `/repairs/${repair.data.id}`, { body: { remark: 'ok' } });
    await shot('repair forbidden', 'get', '/repairs', { auth: bearerUser({ role: 'ADMIN' }) });
    await shot('repair delete', 'delete', `/repairs/${repair.data.id}`);

    const warranty = await shot('warranty create', 'post', '/warranties', {
      body: { serial: SERIAL, devName: 'box', expire: '2030-01-01T00:00:00.000Z' },
    });
    await shot('warranty list', 'get', '/warranties?search=box&expiringSoon=false');
    await shot('warranty by serial', 'get', `/warranties/by-serial/${SERIAL}`);
    await shot('warranty one', 'get', `/warranties/${warranty.data.id}`);
    await shot('warranty update', 'put', `/warranties/${warranty.data.id}`, {
      body: { note: 'n' },
    });
  });

  it('firmware', async () => {
    await shot('firmware latest empty', 'get', '/firmware/latest', { auth: null });
    const firmware = await shot('firmware create', 'post', '/firmware', {
      fields: { version: 'gold-1', name: 'gold' },
      file: { field: 'file', name: 'app.bin', content: Buffer.from('binary') },
    });
    const id = firmware.data.id;
    await shot('firmware duplicate', 'post', '/firmware', {
      fields: { version: 'gold-1', name: 'gold' },
      file: { field: 'file', name: 'app.bin', content: Buffer.from('binary') },
    });
    await shot('firmware no file', 'post', '/firmware', { fields: { version: 'x', name: 'x' } });
    await shot('firmware list', 'get', '/firmware');
    await shot('firmware latest', 'get', '/firmware/latest', { auth: null });
    await shot('firmware one', 'get', `/firmware/${id}`);
    await shot('firmware download', 'get', '/firmware/download/gold-1', { auth: null });
    await shot('firmware update', 'put', `/firmware/${id}`, { fields: { name: 'renamed' } });
    await shot('firmware delete', 'delete', `/firmware/${id}`);
  });

  it('device diagnostics และ user audit', async () => {
    await db.deviceEvents.create({
      data: { id: 'gold-event', serial: SERIAL, severity: 'error', code: 'E1' },
    });
    await db.deviceHealth.create({ data: { serial: SERIAL, rssi: -60 } });
    await shot('diag events', 'get', `/device-diag/events?serial=${SERIAL}`);
    await shot('diag health', 'get', `/device-diag/health?serial=${SERIAL}`);
    await shot('diag health without serial', 'get', '/device-diag/health');
    await sleep(500);
    await shot('user audit', 'get', '/users/e2e-user/audit?limit=5');
    await shot('config delete', 'delete', `/devices/${DEVICE_ID}/config`);
    const probe = await db.probes.findFirstOrThrow({ where: { deviceId: DEVICE_B_ID } });
    await shot('probe delete', 'delete', `/probes/${probe.id}`);
  });

  it('backup และ health', async () => {
    const createAt = new Date('2020-02-10T00:00:00.000Z');
    await db.logDays.create({
      data: { id: 'gold-old', serial: SERIAL_B, sendTime: createAt, createAt, updateAt: createAt },
    });
    await shot('backup export', 'post', '/backup/exports/2020-02');
    await shot('backup months', 'get', '/backup/months');
    await shot('backup restore', 'post', '/backup/restores/2020-02');
    await shot('backup restore again', 'post', '/backup/restores/2020-02');
    await shot('backup remove', 'delete', '/backup/restores/2020-02');
    await shot('backup bad month', 'post', '/backup/exports/202002');
    await db.logDays.deleteMany({ where: { id: 'gold-old' } });
    await shot('health', 'get', '/health', { auth: null });
    // server เก็บผลนี้ไว้ 60 วินาที ค่าจึงขึ้นกับว่าใครเรียกก่อน — ตรวจรูปร่างแทน snapshot
    const archive = await call('get', '/health/archive', { auth: null });
    if (archive.status === 200) {
      expect(Object.keys(archive.body).sort()).toEqual(
        ['checkedAt', 'lastSuccessfulRunAt', 'reasons', 'status', 'tables'].sort(),
      );
      expect(Object.keys(archive.body.tables[0]).sort()).toEqual(
        ['lastExportedMonth', 'overdueMonths', 'pendingMonths', 'table'].sort(),
      );
    } else {
      expect(archive.status).toBe(503);
      expect(archive.body.message).toMatch(/archive degraded/);
    }
  });

  it('SSE: ต้องมี token และรูปแบบ event บนสาย', async () => {
    for (const path of [
      '/telemetry/stream',
      '/notifications/stream',
      '/devices/stream',
      '/stream',
    ]) {
      await shot(`sse no token ${path}`, 'get', path, { auth: null });
    }
    await shot('sse unknown channel', 'get', '/stream?channels=nope');

    const abort = new AbortController();
    const res = await fetch(`${BASE_URL}${API_PREFIX}/telemetry/stream`, {
      headers: { Authorization: bearerUser() },
      signal: abort.signal,
    });
    const reader = res.body!.getReader();
    await sleep(200);
    await ingest({ serial: SERIAL_B, probe: '1', temp: 3, sendTime: new Date().toISOString() });
    let text = '';
    while (!/event: telemetry[\s\S]*\ndata: .*\n\n/.test(text)) {
      const { value, done } = await reader.read();
      if (done) break;
      text += Buffer.from(value).toString();
    }
    abort.abort();
    const event = text.slice(text.indexOf('event: telemetry'));
    const [head, data] = event.split('\ndata: ');
    expect(
      normalize({
        contentType: res.headers.get('content-type'),
        buffering: res.headers.get('x-accel-buffering'),
        encoding: res.headers.get('content-encoding'),
        head,
        data: JSON.parse(data.split('\n')[0]),
      }),
    ).toMatchSnapshot('sse telemetry frame');
  });

  it('ยิงครบทุก route ใน test/blackbox/routes.json', () => {
    // route ของ SSE แบบมี token ถูกคุมใน sse.e2e-spec.ts
    expect(ROUTES.filter((route) => !hit.has(route))).toEqual([]);
  });
});
