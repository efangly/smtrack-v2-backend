import { validatePayload } from '../consumer/validate-payload.util';
import { LegacyNotificationDto } from '../consumer/dto/legacy-notification.dto';
import {
  legacyNotificationBatchSql,
  legacyNotificationRowToPayload,
  parseNotificationBackfillArgs,
} from './legacy-notification-backfill';

const NOW = new Date('2026-12-07T10:00:00Z');

describe('parseNotificationBackfillArgs', () => {
  it('accepts a timestamp range and defaults --to to now', () => {
    const args = parseNotificationBackfillArgs(['--from=2026-12-05T15:10:49Z', '--dry-run'], NOW);
    expect(args).toEqual({
      from: new Date('2026-12-05T15:10:49Z'),
      to: NOW,
      dryRun: true,
      concurrency: 8,
    });
  });

  it('accepts a plain day as midnight UTC', () => {
    expect(parseNotificationBackfillArgs(['--from=2026-12-06'], NOW)).toMatchObject({
      from: new Date('2026-12-06T00:00:00Z'),
    });
  });

  it.each([
    [[], /--from/],
    [['--from=yesterday'], /--from/],
    [['--from=2026-12-08'], /future|before/],
    [['--from=2026-12-01', '--to=2026-12-09'], /future/],
    [['--from=2026-10-01'], /at most 31/],
    [['--from=2026-12-01', '--concurrency=99'], /concurrency/],
  ])('rejects %j', (argv, message) => {
    expect(parseNotificationBackfillArgs(argv, NOW)).toEqual({
      error: expect.stringMatching(message),
    });
  });
});

describe('legacyNotificationRowToPayload', () => {
  const row = {
    id: 'n-1',
    serial: 'S-1',
    message: 'PROBE1/TEMP/OVER/9',
    detail: null,
    createAt: new Date('2026-12-05T21:52:07.000Z'),
  };

  it('keeps the source id and sends wall-clock digits without a timezone', () => {
    expect(legacyNotificationRowToPayload(row)).toEqual({
      sourceId: 'n-1',
      serial: 'S-1',
      message: 'PROBE1/TEMP/OVER/9',
      detail: '',
      createAt: '2026-12-05T21:52:07.000',
    });
  });

  it('is read as Bangkok time by the DTO, same as the live path', async () => {
    const dto = await validatePayload(LegacyNotificationDto, legacyNotificationRowToPayload(row));
    expect(new Date(dto.createAt as string).toISOString()).toBe('2026-12-05T14:52:07.000Z');
  });
});

describe('legacyNotificationBatchSql', () => {
  it('pages by (createAt, id) and shifts the bounds instead of converting the column', () => {
    const sql = legacyNotificationBatchSql();
    expect(sql).toContain('("createAt", id) > ($4::timestamp, $5::text)');
    expect(sql).toContain('"createAt" >= $1::timestamp + make_interval(hours => $3)');
  });
});
