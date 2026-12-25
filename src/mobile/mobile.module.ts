import { Module } from '@nestjs/common';
import { MobileController } from './mobile.controller';
import { MobileService } from './mobile.service';
import { DeviceModule } from '../device/device.module';
import { GraphModule } from '../graph/graph.module';

@Module({
  imports: [DeviceModule, GraphModule],
  controllers: [MobileController],
  providers: [MobileService],
})
export class MobileModule {}
