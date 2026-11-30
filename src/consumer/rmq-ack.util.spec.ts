import { RmqContext } from '@nestjs/microservices';
import { ackOrHold, ackOrNack, holdDelayMs, redact } from './rmq-ack.util';

describe('ackOrNack', () => {
  let ack: jest.Mock;
  let nack: jest.Mock;
  const ctx = () =>
    ({
      getChannelRef: () => ({ ack, nack }),
      getMessage: () => ({}),
    }) as unknown as RmqContext;
  const transient = () => Object.assign(new Error('timeout'), { code: 'P1008' });

  beforeEach(() => {
    ack = jest.fn();
    nack = jest.fn();
  });

  it('error ชั่วคราว: ลองใหม่จนสำเร็จแล้ว ack', async () => {
    const operation = jest.fn().mockRejectedValueOnce(transient()).mockResolvedValue(undefined);

    await ackOrNack(ctx(), 'e', {}, operation, [0, 0]);

    expect(operation).toHaveBeenCalledTimes(2);
    expect(ack).toHaveBeenCalledTimes(1);
    expect(nack).not.toHaveBeenCalled();
  });

  it('error ชั่วคราวไม่หาย: ครบจำนวนครั้งแล้ว nack ไม่ requeue', async () => {
    const operation = jest.fn().mockRejectedValue(transient());

    await ackOrNack(ctx(), 'e', {}, operation, [0, 0]);

    expect(operation).toHaveBeenCalledTimes(3);
    expect(nack).toHaveBeenCalledWith({}, false, false);
    expect(ack).not.toHaveBeenCalled();
  });

  it('error อื่น: nack ทันทีไม่ลองใหม่', async () => {
    const operation = jest.fn().mockRejectedValue(new Error('bad payload'));

    await ackOrNack(ctx(), 'e', {}, operation, [0, 0]);

    expect(operation).toHaveBeenCalledTimes(1);
    expect(nack).toHaveBeenCalled();
  });
});

describe('ackOrHold', () => {
  const ack = jest.fn();
  const nack = jest.fn();
  const ctx = {
    getChannelRef: () => ({ ack, nack }),
    getMessage: () => ({}),
  } as unknown as RmqContext;

  beforeEach(() => jest.clearAllMocks());

  it('สำเร็จ: ack', async () => {
    await expect(
      ackOrHold(
        ctx,
        'e',
        {},
        () => Promise.resolve(),
        3,
        () => 0,
      ),
    ).resolves.toBe(true);
    expect(ack).toHaveBeenCalledTimes(1);
    expect(nack).not.toHaveBeenCalled();
  });

  it('error ใด ๆ: คืนเข้า queue (requeue) ไม่ dead-letter', async () => {
    const delay = jest.fn().mockReturnValue(0);
    const operation = () => Promise.reject(new Error('bad payload'));

    await expect(ackOrHold(ctx, 'e', {}, operation, 2, delay)).resolves.toBe(false);

    expect(nack).toHaveBeenCalledWith({}, false, true);
    expect(ack).not.toHaveBeenCalled();
    expect(delay).toHaveBeenCalledWith(3);
  });

  it('backoff เพิ่มขึ้นและมีเพดาน 30 วินาที', () => {
    expect([1, 2, 3, 6, 1000].map(holdDelayMs)).toEqual([1000, 2000, 4000, 30000, 30000]);
  });
});

describe('redact', () => {
  it('ปิดบังรหัสผ่านและ token ทุกชั้น', () => {
    expect(
      redact({ sn: 'SN-1', password: 'x', installed: { token: 'y', ssid: 'wifi' }, a: [1] }),
    ).toEqual({
      sn: 'SN-1',
      password: '[redacted]',
      installed: { token: '[redacted]', ssid: 'wifi' },
      a: [1],
    });
  });
});
