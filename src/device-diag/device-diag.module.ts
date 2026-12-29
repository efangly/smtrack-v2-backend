import { Module } from '@nestjs/common';
import { DeviceDiagController } from './device-diag.controller';
import { DeviceDiagMqttController } from './device-diag-mqtt.controller';
import { DeviceDiagService } from './device-diag.service';

@Module({
  controllers: [DeviceDiagController, DeviceDiagMqttController],
  providers: [DeviceDiagService],
})
export class DeviceDiagModule {}
