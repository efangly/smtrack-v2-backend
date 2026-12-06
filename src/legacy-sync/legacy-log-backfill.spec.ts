import { CreateTelemetryDto } from '../telemetry/dto/create-telemetry.dto';
import { validatePayload } from '../consumer/validate-payload.util';
import { legacyLogRowToPayload, parseBackfillArgs, rangeCountSql } from './legacy-log-backfill';

const NOW = new Date('2026-12-07T10:00:00Z');

describe('parseBackfillArgs', () => {
  it('defaults to today (exclusive) and 8 workers', () => {
    expect(parseBackfillArgs(['--from=2026-12-01'], NOW)).toEqual({
      from: '2026-12-01',
      to: '2026-12-07',
      dryRun: false,
      concurrency: 8,
    });
  });

  it('accepts --dry-run and explicit range', () => {
    expect(
      parseBackfillArgs(['--from=2026-12-01', '--to=2026-12-04', '--dry-run'], NOW),
    ).toMatchObject({ to: '2026-12-04', dryRun: true });
  });

  it.each([
    [[], /--from/],
    [['--from=2026-12-07'], /before/],
    [['--from=2026-12-01', '--to=2026-12-08'], /after today/],
    [['--from=2026-10-01'], /at most 31/],
    [['--from=2026-12-01', '--concurrency=0'], /concurrency/],
    [['--from=12/01'], /--from/],
  ])('rejects %j', (argv, message) => {
    expect(parseBackfillArgs(argv, NOW)).toEqual({ error: expect.stringMatching(message) });
  });
});

describe('legacyLogRowToPayload', () => {
  const row = {
    serial: 'S-1',
    temp: 4.2,
    sendTime: new Date('2026-12-05T21:52:07.000Z'),
    probe: '1',
    battery: 80,
    tempInternal: null,
    door1: false,
  };

  it('sends the wall-clock digits without a timezone and skips null columns', () => {
    const payload = legacyLogRowToPayload(row);
    expect(payload.sendTime).toBe('2026-12-05T21:52:07.000');
    expect(payload).not.toHaveProperty('tempInternal');
    expect(payload).not.toHaveProperty('humidity');
  });

  it('is read as Bangkok time by the DTO, same as the live path', async () => {
    const dto = await validatePayload(CreateTelemetryDto, legacyLogRowToPayload(row));
    expect(new Date(dto.sendTime as string).toISOString()).toBe('2026-12-05T14:52:07.000Z');
  });
});

describe('rangeCountSql', () => {
  it('shifts the bounds instead of converting the column, and counts distinct (channel, time)', () => {
    const sql = rangeCountSql('"LogDays"', '"serial"', '"sendTime"');
    expect(sql).toContain(`"sendTime" >= $1::timestamp + make_interval(hours => $3)`);
    expect(sql).toContain('count(DISTINCT');
  });
});
