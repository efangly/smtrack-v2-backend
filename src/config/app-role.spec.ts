import { consumersFor, parseAppRole } from './app-role';

describe('APP_ROLE', () => {
  it('ไม่ตั้งค่า = all', () => {
    expect(parseAppRole(undefined)).toBe('all');
    expect(parseAppRole('')).toBe('all');
    expect(parseAppRole('legacy-worker')).toBe('legacy-worker');
  });

  it('ค่าที่ไม่รู้จักทำให้ start ไม่ขึ้น ไม่ใช่ตกไปเป็น all', () => {
    expect(() => parseAppRole('legacy_worker')).toThrow('APP_ROLE');
  });

  it('all: consume ครบ และ legacy sync ตาม LEGACY_SYNC_ENABLED', () => {
    expect(consumersFor('all', false)).toEqual(['mqtt', 'events', 'logs']);
    expect(consumersFor('all', true)).toEqual(['mqtt', 'events', 'logs', 'legacy-sync']);
  });

  it('legacy-worker: consume แค่ legacy sync แม้ไม่ได้ตั้ง LEGACY_SYNC_ENABLED', () => {
    expect(consumersFor('legacy-worker', false)).toEqual(['legacy-sync']);
  });
});
