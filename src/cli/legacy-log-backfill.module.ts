import { Module } from '@nestjs/common';
import { ConfigModule } from '@nestjs/config';
import { EventEmitterModule } from '@nestjs/event-emitter';
import configuration from '../config/configuration';
import { PrismaModule } from '../prisma/prisma.module';
import { RedisModule } from '../redis/redis.module';
import { ObservabilityModule } from '../observability/observability.module';
import { DeviceModule } from '../device/device.module';
import { ProbeModule } from '../probe/probe.module';
import { BackupModule } from '../backup/backup.module';
import { TelemetryService } from '../telemetry/telemetry.service';

/**
 * module แบบเบาสำหรับ CLI เติม log ย้อนหลัง — ใช้ TelemetryService ตัวเดียวกับทางรับสด
 * (ไม่มี controller, MQTT, RabbitMQ consumer, SSE จึงไม่มีการ push event ของ log เก่าไปหา client)
 */
@Module({
  imports: [
    ConfigModule.forRoot({ isGlobal: true, load: [configuration], cache: true }),
    EventEmitterModule.forRoot(),
    ObservabilityModule,
    PrismaModule,
    RedisModule,
    DeviceModule,
    ProbeModule,
    BackupModule,
  ],
  providers: [TelemetryService],
})
export class LegacyLogBackfillCliModule {}
