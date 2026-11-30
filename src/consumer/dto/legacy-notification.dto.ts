import { Transform } from 'class-transformer';
import { IsDateString, IsOptional, IsString } from 'class-validator';
import { CreateNotificationDto } from '../../notification/dto/create-notification.dto';
import { normalizeToUtcIso } from '../../telemetry/dto/create-telemetry.dto';

/**
 * payload `device-notification` จากระบบเดิม — มี identity และเวลาต้นทางเพิ่มจากของ REST
 * แยก class ไว้ ไม่ให้ client ของ REST ตั้งสองค่านี้เองได้ (global ValidationPipe ใช้ whitelist)
 */
export class LegacyNotificationDto extends CreateNotificationDto {
  @IsString()
  @IsOptional()
  sourceId?: string;

  /** เวลาของระบบเดิมเป็นเวลาไทยเหมือน sendTime ของ log จึงแปลงด้วยกฎเดียวกัน */
  @Transform(({ value }) => normalizeToUtcIso(value))
  @IsDateString()
  @IsOptional()
  createAt?: string;
}
