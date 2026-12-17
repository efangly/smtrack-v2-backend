import { ForbiddenException, UnauthorizedException } from '@nestjs/common';

/** ชื่อของ service นี้ใน claim `products` ของ auth-service (auth ADR 0008) */
export const PRODUCT = 'smtrack';

/**
 * tenant ของผู้ใช้ต้องเปิดใช้ product นี้ — auth ใส่ครบทุก product ให้ SUPER/SERVICE แล้ว
 * - ไม่มี claim = token รุ่นเก่า ตอบ 401 ให้ client refresh
 * - มีแต่ไม่มี product นี้ = 403 (ห้ามเป็น 401 ไม่งั้น client จะ refresh วนแล้ว logout)
 */
export function assertProductEnabled(products: unknown): void {
  if (!Array.isArray(products)) {
    throw new UnauthorizedException('token has no products');
  }
  if (!products.includes(PRODUCT)) {
    throw new ForbiddenException('product is not enabled for this tenant');
  }
}
