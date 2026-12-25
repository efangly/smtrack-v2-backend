import { IsOptional, IsString } from 'class-validator';
import { PaginationQueryDto } from '../../common/dto/pagination-query.dto';

export class QueryMobileNotificationDto extends PaginationQueryDto {
  /** จำกัดเฉพาะจุดติดตั้งเดียว — ใช้กับหน้ารายละเอียดอุปกรณ์ */
  @IsString()
  @IsOptional()
  deviceId?: string;
}
