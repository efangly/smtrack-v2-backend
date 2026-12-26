import { diffMetadata, LegacyMetadata, Row, V2_FIELDS, V2Metadata } from './legacy-metadata-diff';

const CREATED = new Date('2026-11-01T00:00:00.000Z');

const blank = (fields: string[]): Row => Object.fromEntries(fields.map((f) => [f, null]));

const legacyDevice: Row = {
  ...blank([...V2_FIELDS.site, ...V2_FIELDS.hardware]),
  deviceId: 'D-1',
  id: 'BOX-A',
  staticName: 'ICU-1',
  hospital: 'T-1',
  ward: 'W-1',
  status: true,
  seq: 1,
  firmware: '1.0.0',
  token: 'secret-token',
  installDate: CREATED,
  online: true,
};

const v2Device: Row = {
  ...blank(V2_FIELDS.site),
  id: 'site-1',
  serial: 'BOX-A',
  staticName: 'ICU-1',
  tenantId: 'T-1',
  departmentId: 'W-1',
  status: true,
  seq: 1,
  firmware: '1.0.0',
  token: 'secret-token',
  installDate: new Date(CREATED),
  online: true,
};

const probeValues: Row = { ...blank(V2_FIELDS.probe), channel: '1', tempMin: 2, tempMax: 8 };
const legacyProbe: Row = { ...probeValues, id: 'P-1', sn: 'BOX-A', siteName: 'ICU-1' };
const v2Probe: Row = { ...probeValues, id: 'probe-1', siteName: 'ICU-1' };

const legacy = (over: Partial<LegacyMetadata> = {}): LegacyMetadata => ({
  devices: [legacyDevice],
  probes: [legacyProbe],
  configs: [],
  repairs: [],
  warranties: [],
  ...over,
});

const v2 = (over: Partial<V2Metadata> = {}): V2Metadata => ({
  devices: [v2Device],
  probes: [v2Probe],
  configs: [],
  repairs: [],
  warranties: [],
  claims: [{ entity: 'probe', legacyId: 'P-1', targetId: 'probe-1' }],
  ...over,
});

describe('diffMetadata', () => {
  it('ข้อมูลตรงกัน — ไม่มี finding', () => {
    expect(diffMetadata(legacy(), v2())).toEqual([]);
  });

  it('รายงานชื่อ field ที่ต่าง โดยไม่มีค่าของแถวหลุดออกมา', () => {
    const findings = diffMetadata(
      legacy(),
      v2({ devices: [{ ...v2Device, token: 'other-token', serial: 'BOX-Z' }] }),
    );

    expect(findings).toEqual([
      { entity: 'device', key: 'ICU-1', severity: 'error', message: 'ค่าไม่ตรง: token, serial' },
    ]);
    expect(JSON.stringify(findings)).not.toContain('-token');
  });

  it('online ไม่ตรงเป็นแค่ warn', () => {
    expect(diffMetadata(legacy(), v2({ devices: [{ ...v2Device, online: false }] }))).toEqual([
      expect.objectContaining({ severity: 'warn', message: 'online ไม่ตรง' }),
    ]);
  });

  it('แถวที่ขาดใน v2 เป็น error', () => {
    expect(diffMetadata(legacy(), v2({ probes: [], claims: [] }))).toEqual([
      { entity: 'probe', key: 'ICU-1#1', severity: 'error', message: 'ไม่มีใน v2' },
    ]);
  });

  it('กล่องของ tenant สาธิตมีเฉพาะใน v2 ได้', () => {
    const demo = { ...v2Device, id: 'demo', staticName: 'V2-Demo', tenantId: 'TID-DEMO-APP' };

    expect(diffMetadata(legacy(), v2({ devices: [v2Device, demo] }))).toEqual([]);
  });

  it('จุดว่างที่เกินใน v2 เป็น warn แต่จุดที่มีกล่องเป็น error', () => {
    const findings = diffMetadata(
      legacy(),
      v2({
        devices: [
          v2Device,
          { ...v2Device, id: 'site-2', staticName: 'GHOST', serial: null },
          { ...v2Device, id: 'site-3', staticName: 'EXTRA', serial: 'BOX-X' },
        ],
      }),
    );

    expect(findings.map((f) => [f.key, f.severity])).toEqual([
      ['GHOST', 'warn'],
      ['EXTRA', 'error'],
    ]);
  });

  it('probe ที่เกิน: ถ้า map ยังถืออยู่แปลว่าการลบไม่ถึง (error) ถ้าไม่มีใครถือเป็น warn', () => {
    const findings = diffMetadata(
      legacy({ probes: [] }),
      v2({ probes: [v2Probe, { ...v2Probe, id: 'probe-auto', channel: '2' }] }),
    );

    expect(findings.map((f) => [f.key, f.severity])).toEqual([
      ['ICU-1#1', 'error'],
      ['ICU-1#2', 'warn'],
    ]);
  });

  it('ระบบเดิมมี probe สองแถวใน channel เดียวกัน — v2 แทนไม่ได้', () => {
    const findings = diffMetadata(
      legacy({ probes: [legacyProbe, { ...legacyProbe, id: 'P-2' }] }),
      v2(),
    );

    expect(findings).toEqual([expect.objectContaining({ key: 'ICU-1#1', severity: 'error' })]);
  });

  it('repair ต้องอยู่กับกล่องเดียวกัน', () => {
    const values = { ...blank(V2_FIELDS.repair), devName: 'ICU-1' };
    const findings = diffMetadata(
      legacy({ repairs: [{ ...values, id: 'R-1', seq: 7, boxSerial: 'BOX-A' }] }),
      v2({ repairs: [{ ...values, id: 'repair-1', seq: 7, serial: 'BOX-B' }] }),
    );

    expect(findings).toEqual([
      { entity: 'repair', key: '7', severity: 'error', message: 'ค่าไม่ตรง: serial' },
    ]);
  });

  it('warranty จับคู่ผ่าน map — แถวที่ไม่มี map เป็นแถวเกิน', () => {
    const values = {
      ...blank(V2_FIELDS.warranty),
      devName: 'ICU-1',
      expire: CREATED,
      status: true,
    };
    const findings = diffMetadata(
      legacy({ warranties: [{ ...values, id: 'W-1', boxSerial: 'BOX-A' }] }),
      v2({
        warranties: [
          { ...values, id: 'warranty-1', serial: 'BOX-A', expire: new Date(CREATED) },
          { ...values, id: 'warranty-native', serial: 'BOX-A' },
        ],
        claims: [
          { entity: 'probe', legacyId: 'P-1', targetId: 'probe-1' },
          { entity: 'warranty', legacyId: 'W-1', targetId: 'warranty-1' },
        ],
      }),
    );

    expect(findings).toEqual([
      expect.objectContaining({ key: 'v2:warranty-native', severity: 'warn' }),
    ]);
  });
});
