import { Controller, Get, Param, Query, Req, UseGuards } from '@nestjs/common';
import { ApiBearerAuth, ApiTags } from '@nestjs/swagger';
import { Request } from 'express';
import { MobileService } from './mobile.service';
import { JwtAuthGuard } from '../common/guards/jwt.guard';
import { JwtPayloadDto } from '../common/dto/payload.dto';
import { QueryMobileNotificationDto } from './dto/query-mobile-notification.dto';

@ApiTags('mobile')
@ApiBearerAuth('jwt')
@Controller('mobile')
@UseGuards(JwtAuthGuard)
export class MobileController {
  constructor(private readonly mobileService: MobileService) {}

  @Get()
  findNotification(
    @Query() query: QueryMobileNotificationDto,
    @Req() req: Request & { user: JwtPayloadDto },
  ) {
    return this.mobileService.findNotification(query, req.user);
  }

  @Get('department/:departmentId')
  findByDepartment(
    @Param('departmentId') departmentId: string,
    @Req() req: Request & { user: JwtPayloadDto },
  ) {
    return this.mobileService.findByDepartment(departmentId, req.user);
  }

  @Get('device/:serialOrName/graph')
  graph(
    @Param('serialOrName') serialOrName: string,
    @Req() req: Request & { user: JwtPayloadDto },
  ) {
    return this.mobileService.graph(serialOrName, req.user);
  }
}
