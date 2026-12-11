import { ConfigService } from '@nestjs/config';
import { buildRmqLogOptions, buildRmqOptions } from './rabbitmq.config';

const configWith = (values: Record<string, unknown>) =>
  ({ get: (key: string) => values[key] }) as unknown as ConfigService;

describe('rabbitmq consumer prefetch', () => {
  it.each([
    ['device_online_queue', buildRmqOptions],
    ['log_queue', buildRmqLogOptions],
  ])('%s จำกัด prefetchCount ตามค่า config', (_name, build) => {
    const opts = build(configWith({ 'rabbitmq.prefetchCount': 20 })).options as {
      prefetchCount?: number;
    };
    expect(opts.prefetchCount).toBe(20);
  });

  it.each([buildRmqOptions, buildRmqLogOptions])(
    'fallback เป็น 1 เมื่อไม่ตั้งค่า (ไม่ unlimited)',
    (build) => {
      const opts = build(configWith({})).options as { prefetchCount?: number };
      expect(opts.prefetchCount).toBe(1);
    },
  );
});
