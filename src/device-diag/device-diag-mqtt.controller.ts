import { Controller, UseFilters, ValidationPipe } from '@nestjs/common';
import { Ctx, EventPattern, MqttContext, Payload, Transport } from '@nestjs/microservices';
import { MqttExceptionFilter } from '../common/filters/mqtt-exception.filter';
import { MetricsService } from '../observability/metrics.service';
import { sharedSubscription } from '../mqtt/shared-subscription';
import { DeviceDiagService } from './device-diag.service';
import { DeviceEventDto } from './dto/device-event.dto';
import { DeviceHealthDto } from './dto/device-health.dto';

// คนละ group กับ devices/+/log
const EVENT_SUBSCRIPTION = sharedSubscription('devices/+/event', '-diag');
const HEALTH_SUBSCRIPTION = sharedSubscription('devices/+/health', '-diag');

const payloadPipe = () => new ValidationPipe({ transform: true, whitelist: true });

/** serial เอาจาก topic เท่านั้น ไม่เชื่อค่าใน payload (broker ACL คุม topic ได้ คุม payload ไม่ได้) */
@Controller()
@UseFilters(new MqttExceptionFilter())
export class DeviceDiagMqttController {
  constructor(
    private readonly diagService: DeviceDiagService,
    private readonly metrics: MetricsService,
  ) {}

  @EventPattern(EVENT_SUBSCRIPTION, Transport.MQTT)
  async handleEvent(
    @Payload(payloadPipe()) payload: DeviceEventDto,
    @Ctx() context: MqttContext,
  ): Promise<void> {
    const topic = context.getTopic();
    await this.record(topic, () => this.diagService.recordEvent(this.serialOf(topic), payload));
  }

  @EventPattern(HEALTH_SUBSCRIPTION, Transport.MQTT)
  async handleHealth(
    @Payload(payloadPipe()) payload: DeviceHealthDto,
    @Ctx() context: MqttContext,
  ): Promise<void> {
    const topic = context.getTopic();
    await this.record(topic, () => this.diagService.recordHealth(this.serialOf(topic), payload));
  }

  private async record(topic: string, run: () => Promise<unknown>): Promise<void> {
    try {
      await run();
      this.metrics.recordMqttMessage(topic, 'success');
    } catch (err) {
      this.metrics.recordMqttMessage(topic, 'error');
      throw err;
    }
  }

  private serialOf(topic: string): string {
    return topic.split('/')[1];
  }
}
