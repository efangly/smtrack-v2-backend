import { Module } from '@nestjs/common';
import { ConfigModule } from '@nestjs/config';
import { EventEmitterModule } from '@nestjs/event-emitter';
import configuration from '../config/configuration';
import { PrismaModule } from '../prisma/prisma.module';
import { RedisModule } from '../redis/redis.module';
import { ObservabilityModule } from '../observability/observability.module';
import { DeviceModule } from '../device/device.module';
import { ProbeModule } from '../probe/probe.module';

/**
 * module แบบเบาสำหรับ CLI เติมแจ้งเตือนย้อนหลัง — ไม่มี MQTT / SSE / RabbitMQ
 * จึงไม่มีการ fan-out (push/SSE) ของแจ้งเตือนเก่าไปหาผู้ใช้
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
  ],
})
export class LegacyNotificationBackfillCliModule {}
