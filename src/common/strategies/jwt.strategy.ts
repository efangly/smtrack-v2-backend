import { ForbiddenException, Injectable, UnauthorizedException } from '@nestjs/common';
import { PassportStrategy } from '@nestjs/passport';
import { ConfigService } from '@nestjs/config';
import { Request } from 'express';
import { ExtractJwt, Strategy } from 'passport-jwt';
import { JwtPayloadDto } from '../dto/payload.dto';
import { scopeFromClaims } from '../auth/access-scope';
import { assertProductEnabled } from '../auth/product-access';
import { Role } from '../enums/role.enum';

const READ_METHODS = new Set(['GET', 'HEAD', 'OPTIONS']);

@Injectable()
export class JwtStrategy extends PassportStrategy(Strategy, 'jwt') {
  private readonly guestTenantId?: string;

  constructor(config: ConfigService) {
    super({
      jwtFromRequest: ExtractJwt.fromAuthHeaderAsBearerToken(),
      secretOrKey: config.get<string>('jwtSecret') ?? '',
      ignoreExpiration: false,
      passReqToCallback: true,
    });
    this.guestTenantId = config.get<string>('guestTenantId');
  }

  /** จุดเดียวที่อ่าน claim ของ auth-service — payload เปลี่ยนเมื่อไรแก้ที่นี่กับ access-scope.ts */
  async validate(req: Request, payload: any): Promise<JwtPayloadDto> {
    // auth-service ใส่ typ ทุก token และปฏิเสธ token ที่ไม่มี typ — ทำแบบเดียวกัน
    if (payload?.typ !== 'access') {
      throw new UnauthorizedException('invalid token type');
    }
    assertProductEnabled(payload.products);
    // GUEST อ่านได้อย่างเดียว — กันที่นี่จุดเดียว route ใหม่จึงไม่ต้องจำใส่ @Roles เอง
    const isGuest = payload.role === Role.GUEST;
    if (isGuest && !READ_METHODS.has(req.method)) {
      throw new ForbiddenException('guest is read-only');
    }
    const scope = scopeFromClaims(payload, this.guestTenantId);
    if (!scope) {
      // 403 ไม่ใช่ 401 — refresh token ไม่ช่วย ไม่ให้แอปวน refresh
      if (isGuest) throw new ForbiddenException('guest access is not available');
      throw new UnauthorizedException('token has no tenant');
    }
    return { id: payload.id, name: payload.name, role: payload.role, scope };
  }
}
