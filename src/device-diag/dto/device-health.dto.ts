import { Transform } from 'class-transformer';
import { IsDateString, IsInt, IsOptional, IsString, Max, MaxLength, Min } from 'class-validator';
import { normalizeToUtcIso } from '../../telemetry/dto/create-telemetry.dto';

const INT4_MAX = 2_147_483_647;

/** payload ของ devices/{serial}/health — serial เอาจาก topic เท่านั้น */
export class DeviceHealthDto {
  /** dBm */
  @IsInt()
  @Min(-200)
  @Max(0)
  @IsOptional()
  rssi?: number;

  @IsInt()
  @Min(0)
  @Max(INT4_MAX)
  @IsOptional()
  freeHeap?: number;

  @IsInt()
  @Min(0)
  @Max(INT4_MAX)
  @IsOptional()
  uptime?: number;

  @IsInt()
  @Min(0)
  @Max(100)
  @IsOptional()
  battery?: number;

  @IsString()
  @IsOptional()
  @MaxLength(32)
  firmware?: string;

  @Transform(({ value }) => normalizeToUtcIso(value))
  @IsDateString()
  @IsOptional()
  reportedAt?: string;
}
