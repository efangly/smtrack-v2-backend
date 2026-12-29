import { Controller, Get, Query, UseGuards } from '@nestjs/common';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { DeviceEvents, DeviceHealth } from '../generated/prisma/client';
import { JwtAuthGuard } from '../common/guards/jwt.guard';
import { RolesGuard } from '../common/guards/roles.guard';
import { Roles } from '../common/decorators/roles.decorator';
import { Role } from '../common/enums/role.enum';
import { Paginated } from '../common/pagination/paginated.dto';
import { DeviceDiagService } from './device-diag.service';
import { QueryDeviceEventsDto, QueryDeviceHealthDto } from './dto/query-diag.dto';

// ข้อมูลของเจ้าของระบบ ไม่เปิดให้ผู้ใช้ฝั่ง tenant (รวม ADMIN)
@ApiTags('device-diag')
@ApiBearerAuth('jwt')
@UseGuards(JwtAuthGuard, RolesGuard)
@Roles(Role.SUPER, Role.SERVICE)
@Controller('device-diag')
export class DeviceDiagController {
  constructor(private readonly diagService: DeviceDiagService) {}

  @Get('events')
  findEvents(@Query() query: QueryDeviceEventsDto): Promise<Paginated<DeviceEvents>> {
    return this.diagService.findEvents(query);
  }

  @Get('health')
  findHealth(@Query() query: QueryDeviceHealthDto): Promise<Paginated<DeviceHealth>> {
    return this.diagService.findHealth(query);
  }
}
