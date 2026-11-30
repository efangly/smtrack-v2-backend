import { Controller, Logger } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { Ctx, EventPattern, Payload, RmqContext, Transport } from '@nestjs/microservices';
import { ackOrHold } from '../consumer/rmq-ack.util';
import { validatePayload } from '../consumer/validate-payload.util';
import { MetricsService } from '../observability/metrics.service';
import {
  LegacyConfigDto,
  LegacyDeletedDto,
  LegacyDeviceDeletedDto,
  LegacyDeviceDto,
  LegacyDeviceSwappedDto,
  LegacyProbeDto,
  LegacyRepairDto,
  LegacyWarrantyDto,
} from './dto/legacy-snapshot.dto';
import { LegacySyncPatterns as P } from './legacy-sync.patterns';
import { LegacySyncService, SyncOutcome } from './legacy-sync.service';

/**
 * รับ snapshot metadata จากระบบเดิม (ADR-0007) — handler แค่ validate แล้วเรียก LegacySyncService
 *
 * runtime event (device-log, device-notification, device-online/offline) ที่มาทาง exchange เดียวกัน
 * ถูก route ไป consumer เดิมใน src/consumer/ ตาม pattern ไม่ผ่าน controller นี้
 * ต้องประมวลผลตามลำดับ: ข้อความที่พังจะถูกคืนเข้า queue แล้วลองใหม่ ไม่ข้ามไปข้อความถัดไป (ackOrHold)
 * ข้อความที่ไม่มีวันสำเร็จต้องให้คนสั่งข้ามด้วย `cli/legacy-dlq skip`
 */
@Controller()
export class LegacySyncController {
  private readonly logger = new Logger(LegacySyncController.name);
  private readonly queue: string;
  /** จำนวนครั้งที่พังติดกัน ใช้คิด backoff — prefetch 1 จึงเป็นของข้อความหัวคิวเสมอ */
  private failures = 0;

  constructor(
    private readonly sync: LegacySyncService,
    private readonly metrics: MetricsService,
    config: ConfigService,
  ) {
    this.queue = config.get<string>('legacySync.queue') ?? 'legacy_sync_queue';
  }

  @EventPattern(P.DEVICE_UPSERTED, Transport.RMQ)
  deviceUpserted(@Payload() payload: unknown, @Ctx() ctx: RmqContext) {
    return this.handle(ctx, P.DEVICE_UPSERTED, payload, LegacyDeviceDto, (d) =>
      this.sync.upsertDevice(d),
    );
  }

  @EventPattern(P.DEVICE_DELETED, Transport.RMQ)
  deviceDeleted(@Payload() payload: unknown, @Ctx() ctx: RmqContext) {
    return this.handle(ctx, P.DEVICE_DELETED, payload, LegacyDeviceDeletedDto, (d) =>
      this.sync.deleteDevice(d),
    );
  }

  @EventPattern(P.DEVICE_SWAPPED, Transport.RMQ)
  deviceSwapped(@Payload() payload: unknown, @Ctx() ctx: RmqContext) {
    return this.handle(ctx, P.DEVICE_SWAPPED, payload, LegacyDeviceSwappedDto, (d) =>
      this.sync.swapDevice(d),
    );
  }

  @EventPattern(P.PROBE_UPSERTED, Transport.RMQ)
  probeUpserted(@Payload() payload: unknown, @Ctx() ctx: RmqContext) {
    return this.handle(ctx, P.PROBE_UPSERTED, payload, LegacyProbeDto, (d) =>
      this.sync.upsertProbe(d),
    );
  }

  @EventPattern(P.PROBE_DELETED, Transport.RMQ)
  probeDeleted(@Payload() payload: unknown, @Ctx() ctx: RmqContext) {
    return this.handle(ctx, P.PROBE_DELETED, payload, LegacyDeletedDto, (d) =>
      this.sync.deleteProbe(d),
    );
  }

  @EventPattern(P.CONFIG_UPSERTED, Transport.RMQ)
  configUpserted(@Payload() payload: unknown, @Ctx() ctx: RmqContext) {
    return this.handle(ctx, P.CONFIG_UPSERTED, payload, LegacyConfigDto, (d) =>
      this.sync.upsertConfig(d),
    );
  }

  @EventPattern(P.CONFIG_DELETED, Transport.RMQ)
  configDeleted(@Payload() payload: unknown, @Ctx() ctx: RmqContext) {
    return this.handle(ctx, P.CONFIG_DELETED, payload, LegacyDeletedDto, (d) =>
      this.sync.deleteConfig(d),
    );
  }

  @EventPattern(P.REPAIR_UPSERTED, Transport.RMQ)
  repairUpserted(@Payload() payload: unknown, @Ctx() ctx: RmqContext) {
    return this.handle(ctx, P.REPAIR_UPSERTED, payload, LegacyRepairDto, (d) =>
      this.sync.upsertRepair(d),
    );
  }

  @EventPattern(P.REPAIR_DELETED, Transport.RMQ)
  repairDeleted(@Payload() payload: unknown, @Ctx() ctx: RmqContext) {
    return this.handle(ctx, P.REPAIR_DELETED, payload, LegacyDeletedDto, (d) =>
      this.sync.deleteRepair(d),
    );
  }

  @EventPattern(P.WARRANTY_UPSERTED, Transport.RMQ)
  warrantyUpserted(@Payload() payload: unknown, @Ctx() ctx: RmqContext) {
    return this.handle(ctx, P.WARRANTY_UPSERTED, payload, LegacyWarrantyDto, (d) =>
      this.sync.upsertWarranty(d),
    );
  }

  @EventPattern(P.WARRANTY_DELETED, Transport.RMQ)
  warrantyDeleted(@Payload() payload: unknown, @Ctx() ctx: RmqContext) {
    return this.handle(ctx, P.WARRANTY_DELETED, payload, LegacyDeletedDto, (d) =>
      this.sync.deleteWarranty(d),
    );
  }

  private async handle<T>(
    ctx: RmqContext,
    pattern: string,
    payload: unknown,
    dto: new () => T,
    apply: (dto: T) => Promise<SyncOutcome>,
  ): Promise<void> {
    const operation = async () => {
      try {
        // validate ข้างใน ackOrHold ไม่ใช่ที่ @Payload() — เหตุผลใน validate-payload.util.ts
        const outcome = await apply(await validatePayload(dto, payload));
        if (outcome !== 'applied') this.logger.debug(`${pattern}: ${outcome}`);
        this.metrics.recordRmqMessage(this.queue, 'success');
      } catch (err) {
        this.metrics.recordRmqMessage(this.queue, 'error');
        throw err;
      }
    };
    const acked = await ackOrHold(ctx, pattern, payload, operation, this.failures);
    this.failures = acked ? 0 : this.failures + 1;
  }
}
