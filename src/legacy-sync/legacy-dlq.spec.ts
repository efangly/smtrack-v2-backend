import type { ConfirmChannel } from 'amqplib';
import { normalizeToUtcIso } from '../telemetry/dto/create-telemetry.dto';
import { replayQueue, stampNotificationTime } from './legacy-dlq';

const DEAD_LETTERED_UTC = '2026-12-02T20:30:15.000Z';
const headers = (queue = 'log_queue') => ({
  'x-death': [
    {
      queue,
      reason: 'rejected' as const,
      count: 1,
      exchange: '',
      'routing-keys': [queue],
      time: { '!': 'timestamp' as const, value: Date.parse(DEAD_LETTERED_UTC) / 1000 },
    },
  ],
});
const message = (pattern: string, data: Record<string, unknown>) =>
  Buffer.from(JSON.stringify({ pattern, data }));
const notification = { serial: 'BOX-1', message: 'AC/OFF', detail: '' };
const parse = (content: Buffer) =>
  JSON.parse(content.toString()) as { data: { createAt?: string } };

describe('stampNotificationTime', () => {
  it('เติม createAt ที่ consumer แปลงกลับได้เวลาเข้า DLQ ตรงกัน (ข้ามวันตามเวลาไทย)', () => {
    const result = stampNotificationTime(
      message('device-notification', notification),
      headers(),
      'log_queue',
    );

    const { createAt } = parse(result.content).data;
    expect(result.outcome).toBe('stamped');
    expect(createAt).toBe('2026-12-03T03:30:15.000');
    expect(new Date(normalizeToUtcIso(createAt) as string).toISOString()).toBe(DEAD_LETTERED_UTC);
    expect(parse(result.content).data).toMatchObject(notification);
  });

  it.each([
    ['มี createAt อยู่แล้ว', message('device-notification', { createAt: '2026-12-01T10:00:00' })],
    ['pattern อื่น', message('device-log', { serial: 'BOX-1' })],
    ['ไม่ใช่ JSON', Buffer.from('not json')],
  ])('ไม่แก้ข้อความเมื่อ%s', (_name, content) => {
    const result = stampNotificationTime(content, headers(), 'log_queue');

    expect(result).toEqual({ content, outcome: 'unchanged' });
  });

  it.each([
    ['ไม่มี header', undefined],
    ['x-death เป็นของ queue อื่น', headers('other_queue')],
  ])('รายงาน unstamped เมื่อ%s', (_name, input) => {
    const content = message('device-notification', notification);

    expect(stampNotificationTime(content, input, 'log_queue')).toEqual({
      content,
      outcome: 'unstamped',
    });
  });
});

describe('replayQueue', () => {
  it('ส่งข้อความที่เติมเวลาแล้วกลับเข้า queue และนับผล', async () => {
    const queued = [
      message('device-notification', notification),
      message('device-log', { serial: 'BOX-1' }),
    ].map((content) => ({ content, properties: { headers: headers() } }));
    const sent: Buffer[] = [];
    const channel = {
      checkQueue: jest.fn().mockResolvedValue({ messageCount: queued.length }),
      get: jest.fn(() => Promise.resolve(queued.shift() ?? false)),
      sendToQueue: jest.fn((_queue: string, content: Buffer) => sent.push(content)),
      waitForConfirms: jest.fn().mockResolvedValue(undefined),
      ack: jest.fn(),
    };

    const result = await replayQueue(
      channel as unknown as ConfirmChannel,
      'log_queue_dlq',
      'log_queue',
    );

    expect(result).toEqual({ moved: 2, stamped: 1 });
    expect(parse(sent[0]).data.createAt).toBe('2026-12-03T03:30:15.000');
    expect(parse(sent[1]).data.createAt).toBeUndefined();
    expect(channel.ack).toHaveBeenCalledTimes(2);
  });

  it('หยุดและคืนข้อความเข้า DLQ เมื่อหาเวลาของแจ้งเตือนไม่ได้', async () => {
    const queued = { content: message('device-notification', notification), properties: {} };
    const channel = {
      checkQueue: jest.fn().mockResolvedValue({ messageCount: 1 }),
      get: jest.fn().mockResolvedValue({ ...queued, properties: { headers: undefined } }),
      sendToQueue: jest.fn(),
      waitForConfirms: jest.fn(),
      ack: jest.fn(),
      nack: jest.fn(),
    };

    await expect(
      replayQueue(channel as unknown as ConfirmChannel, 'log_queue_dlq', 'log_queue'),
    ).rejects.toThrow('หยุด replay');

    expect(channel.nack).toHaveBeenCalledWith(expect.anything(), false, true);
    expect(channel.sendToQueue).not.toHaveBeenCalled();
    expect(channel.ack).not.toHaveBeenCalled();
  });
});
