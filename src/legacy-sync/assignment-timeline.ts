/**
 * สร้างย้อนหลังว่า "กล่องไหนอยู่จุดไหน ช่วงเวลาใด" จากสถานะปัจจุบันของ v2 กับบันทึกการเปลี่ยนกล่อง
 * ของระบบเดิม (history ใน InfluxDB: `Change device: <กล่องเก่า> to <กล่องใหม่>/<ผู้ใช้>`)
 */

export interface SwapEvent {
  /** UTC จริง — device-service ใส่ `new Date()` ตรง ๆ */
  at: Date;
  removed: string;
  installed: string;
}

export interface Interval {
  serial: string;
  /** null = ไม่รู้ว่ากล่องอยู่จุดไหนในช่วงนี้ */
  deviceId: string | null;
  from: Date;
  /** null = จนถึงปัจจุบัน */
  to: Date | null;
}

const MESSAGE = /^Change device: (\S+) to ([^/\s]+)/;

/** แยก CSV หนึ่งบรรทัด รองรับค่าที่ครอบด้วยเครื่องหมายคำพูด (ชื่อผู้ใช้อาจมีจุลภาค) */
function splitCsv(line: string): string[] {
  const cells: string[] = [];
  let cell = '';
  let quoted = false;
  for (let i = 0; i < line.length; i++) {
    const char = line[i];
    if (quoted) {
      if (char !== '"') cell += char;
      else if (line[i + 1] === '"') cell += line[++i];
      else quoted = false;
    } else if (char === '"') quoted = true;
    else if (char === ',') {
      cells.push(cell);
      cell = '';
    } else cell += char;
  }
  cells.push(cell);
  return cells;
}

/**
 * อ่านผล export ของ InfluxDB (CSV ที่มีคอลัมน์ `_time` และ `_value`)
 * ข้อความที่ขึ้นต้นด้วย `Change device:` แต่อ่านไม่ได้ต้อง throw — ข้ามไปเงียบ ๆ จะทำให้ประวัติไปผิดจุด
 */
export function parseSwapCsv(content: string): SwapEvent[] {
  let header: string[] | null = null;
  let hasHeader = false;
  const events = new Map<string, SwapEvent>();

  for (const line of content.split(/\r?\n/)) {
    // บรรทัดว่างคั่นระหว่างตารางของ annotated CSV ตารางถัดไปมี header ใหม่
    if (!line.trim()) {
      header = null;
      continue;
    }
    if (line.startsWith('#')) continue;
    const cells = splitCsv(line);
    if (cells.includes('_time') && cells.includes('_value')) {
      header = cells;
      hasHeader = true;
      continue;
    }
    if (!header) throw new Error('ไฟล์ swap ต้องมี header ที่มีคอลัมน์ _time และ _value');

    const value = cells[header.indexOf('_value')] ?? '';
    if (!value.startsWith('Change device:')) continue;
    const match = MESSAGE.exec(value);
    const time = cells[header.indexOf('_time')] ?? '';
    const at = new Date(time);
    if (!match || !/(Z|[+-]\d{2}:\d{2})$/.test(time) || Number.isNaN(at.getTime())) {
      throw new Error(`อ่านบันทึกการเปลี่ยนกล่องไม่ได้ (_time=${time || '-'})`);
    }
    const event = { at, removed: match[1], installed: match[2] };
    events.set(`${at.toISOString()}|${event.removed}|${event.installed}`, event);
  }

  if (!hasHeader) throw new Error('ไฟล์ swap ต้องมี header ที่มีคอลัมน์ _time และ _value');
  return [...events.values()].sort((a, b) => a.at.getTime() - b.at.getTime());
}

/**
 * ไล่ย้อนจากปัจจุบัน: การเปลี่ยนกล่อง A → B ทำให้สองกล่องแลกจุดกัน ย้อนข้ามเหตุการณ์จึงสลับกลับ
 *
 * @param current serial → deviceId ของจุดที่กล่องติดอยู่ตอนนี้
 * @param completeSince บันทึกการเปลี่ยนกล่องครบตั้งแต่เวลานี้ ก่อนหน้านั้นถือว่าไม่รู้
 */
export function buildTimeline(
  current: ReadonlyMap<string, string>,
  events: SwapEvent[],
  completeSince: Date,
): Interval[] {
  const relevant = events.filter((e) => e.at > completeSince).sort((a, b) => +b.at - +a.at);
  const position = new Map<string, string | null>(current);
  /** เวลาสิ้นสุดของช่วงที่กำลังไล่อยู่ของแต่ละกล่อง */
  const until = new Map<string, Date | null>();
  const intervals: Interval[] = [];

  const close = (serial: string, from: Date) => {
    intervals.push({
      serial,
      deviceId: position.get(serial) ?? null,
      from,
      to: until.get(serial) ?? null,
    });
    until.set(serial, from);
  };

  for (const { at, removed, installed } of relevant) {
    close(removed, at);
    close(installed, at);
    const removedAfter = position.get(removed) ?? null;
    position.set(removed, position.get(installed) ?? null);
    position.set(installed, removedAfter);
  }
  for (const serial of position.keys()) close(serial, completeSince);

  return intervals.sort((a, b) => a.serial.localeCompare(b.serial) || +a.from - +b.from);
}

export function indexTimeline(intervals: Interval[]): (serial: string, at: Date) => string | null {
  const bySerial = new Map<string, Interval[]>();
  for (const interval of intervals) {
    const list = bySerial.get(interval.serial);
    if (list) list.push(interval);
    else bySerial.set(interval.serial, [interval]);
  }
  return (serial, at) =>
    bySerial.get(serial)?.find((i) => at >= i.from && (i.to === null || at < i.to))?.deviceId ??
    null;
}
