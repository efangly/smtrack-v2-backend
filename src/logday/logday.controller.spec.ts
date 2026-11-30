import { BadRequestException } from '@nestjs/common';
import { LogdayController } from './logday.controller';

describe('LogdayController — HTTP ingest จากอุปกรณ์', () => {
  const ingest = jest.fn(async (dto: unknown) => dto);
  const controller = new LogdayController({} as never, { ingest } as never, {} as never);
  const request = { user: { sn: 'SN-TOKEN' } } as never;
  /** กล่องส่งเวลาไทยแต่ต่อท้าย Z */
  const entry = (probe: string) => ({
    serial: 'SN-SPOOF',
    probe,
    temp: 4.5,
    sendTime: '2026-11-27T15:47:22.000Z',
  });

  beforeEach(() => ingest.mockClear());

  it.each([
    ['ค่าเดียว', entry('1'), 1],
    ['เป็นชุด', [entry('1'), entry('2')], 2],
  ])('แปลงเวลาและใช้ serial จาก token (%s)', async (_label, body, count) => {
    await controller.create(body as never, request);

    expect(ingest).toHaveBeenCalledTimes(count);
    for (const [dto] of ingest.mock.calls) {
      expect(dto).toMatchObject({ serial: 'SN-TOKEN', sendTime: '2026-11-27T15:47:22.000+07:00' });
    }
  });

  it('ตัด field ที่ไม่รู้จักทิ้ง ไม่ปฏิเสธ', async () => {
    await controller.create({ ...entry('1'), extra: 'x' } as never, request);

    expect(ingest.mock.calls[0][0]).not.toHaveProperty('extra');
  });

  it.each([
    ['ชนิดผิด', [entry('1'), { ...entry('2'), temp: 'hot' }]],
    ['ไม่ใช่ object', ['x']],
    ['ว่าง', null],
  ])('payload เสีย (%s) ตอบ 400 และไม่บันทึกสักแถว', async (_label, body) => {
    await expect(controller.create(body as never, request)).rejects.toThrow(BadRequestException);

    expect(ingest).not.toHaveBeenCalled();
  });
});
