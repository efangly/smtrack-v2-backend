import { Transform } from 'class-transformer';
import {
  IsDateString,
  IsIn,
  IsInt,
  IsNotEmpty,
  IsObject,
  IsOptional,
  IsString,
  Max,
  MaxLength,
  Min,
} from 'class-validator';
import { normalizeToUtcIso } from '../../telemetry/dto/create-telemetry.dto';

export const EVENT_SEVERITIES = ['info', 'warning', 'error', 'critical'] as const;
export type EventSeverity = (typeof EVENT_SEVERITIES)[number];

/** payload ของ devices/{serial}/event — serial เอาจาก topic เท่านั้น */
export class DeviceEventDto {
  @IsIn(EVENT_SEVERITIES)
  severity!: EventSeverity;

  @IsString()
  @IsNotEmpty()
  @MaxLength(64)
  code!: string;

  @IsString()
  @IsOptional()
  @MaxLength(500)
  message?: string;

  /** ข้อมูลประกอบอิสระ จำกัดขนาดใน DeviceDiagService */
  @IsObject()
  @IsOptional()
  context?: Record<string, unknown>;

  @IsString()
  @IsOptional()
  @MaxLength(32)
  firmware?: string;

  @IsInt()
  @Min(1)
  @Max(1_000_000)
  @IsOptional()
  count?: number;

  /** เวลาท้องถิ่นไทย ตีความแบบเดียวกับ sendTime ของ telemetry */
  @Transform(({ value }) => normalizeToUtcIso(value))
  @IsDateString()
  @IsOptional()
  occurredAt?: string;
}
