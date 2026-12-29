import { IsDateString, IsIn, IsNotEmpty, IsOptional, IsString } from 'class-validator';
import { PaginationQueryDto } from '../../common/dto/pagination-query.dto';
import { EVENT_SEVERITIES, EventSeverity } from './device-event.dto';

export class QueryDeviceEventsDto extends PaginationQueryDto {
  @IsString()
  @IsOptional()
  serial?: string;

  @IsIn(EVENT_SEVERITIES)
  @IsOptional()
  severity?: EventSeverity;

  @IsString()
  @IsOptional()
  code?: string;

  @IsDateString()
  @IsOptional()
  from?: string;

  @IsDateString()
  @IsOptional()
  to?: string;
}

export class QueryDeviceHealthDto extends PaginationQueryDto {
  @IsString()
  @IsNotEmpty()
  serial!: string;

  @IsDateString()
  @IsOptional()
  from?: string;

  @IsDateString()
  @IsOptional()
  to?: string;
}
