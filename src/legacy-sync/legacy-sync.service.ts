import { Injectable, Logger } from '@nestjs/common';
import { EventEmitter2 } from '@nestjs/event-emitter';
import { Devices, LegacySyncMap } from '../generated/prisma/client';
import { PrismaService } from '../prisma/prisma.service';
import { RedisService } from '../redis/redis.service';
import { DeviceAssignmentService } from '../device/device-assignment.service';
import { DEVICE_ALL_KEY_PREFIX, deviceOneKey } from '../device/device.service';
import { AppEvents } from '../common/events/app-events';
import { buildDeviceChangedEvent, DeviceChangeAction } from '../common/events/device-changed.event';
import { buildProbeChangedEvent, ProbeChangeAction } from '../common/events/probe-changed.event';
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
import {
  toConfigFields,
  toHardwareFields,
  toInstallPointFields,
  toProbeFields,
  toRepairFields,
  toWarrantyFields,
} from './legacy-mapper';

export type LegacyEntity = 'device' | 'probe' | 'config' | 'repair' | 'warranty';

/** applied = เขียนลง v2 แล้ว, stale = มี snapshot ใหม่กว่า apply ไปแล้ว, retired = แถวเดิมถูกแทน/ลบไปแล้ว */
export type SyncOutcome = 'applied' | 'stale' | 'retired';

/** ข้อมูลอ้างอิงที่ snapshot ชี้ถึงยังไม่มีใน v2 — throw เพื่อให้ message เข้า DLQ แล้ว replay ทีหลัง */
export class LegacyReferenceMissingError extends Error {}

const SWAP_REASON = 'legacy sync';

/**
 * Legacy sync (ADR-0007): apply snapshot จากระบบเดิมลง v2 แบบ idempotent
 *
 * - last-writer-wins ตาม `updateAt` ของระบบเดิม เก็บไว้ใน legacy_sync_map — redeliver/สลับลำดับได้ไม่พัง
 * - ไม่ต้อง lock: queue เป็น single-active-consumer + prefetch 1 (ดู buildRmqLegacySyncOptions)
 *   และ CLI backfill รันก่อนเปิด consume (ลำดับขั้นใน docs/legacy-sync-contract.md)
 * - ห้ามเขียน `Devices.serial` ตรง ๆ — เปลี่ยนกล่องต้องผ่าน DeviceAssignmentService.assign เสมอ
 */
@Injectable()
export class LegacySyncService {
  private readonly logger = new Logger(LegacySyncService.name);

  constructor(
    private readonly prisma: PrismaService,
    private readonly redis: RedisService,
    private readonly events: EventEmitter2,
    private readonly assignments: DeviceAssignmentService,
  ) {}

  // ─── device (จุดติดตั้ง + กล่อง) ────────────────────────────────────────────

  async upsertDevice(d: LegacyDeviceDto): Promise<SyncOutcome> {
    const gate = await this.gate('device', d.deviceId, d.updateAt);
    if (gate.outcome) return gate.outcome;

    const serial = d.id;
    await this.upsertHardware(d);

    // จุดติดตั้งเดิมหาจาก map ก่อน (ทนต่อการเปลี่ยน staticName) แล้วค่อยหาจาก staticName
    // (backfill ครั้งแรก หรือแถวใหม่ของระบบเดิมที่มาแทนกล่องเสียที่จุดเดิม = Swap)
    let target: Devices | null = gate.map
      ? await this.prisma.devices.findUnique({ where: { id: gate.map.targetId } })
      : null;
    target ??= await this.prisma.devices.findUnique({ where: { staticName: d.staticName } });

    let action: DeviceChangeAction = 'updated';
    if (!target) {
      target = await this.prisma.devices.create({
        data: { ...toInstallPointFields(d), online: d.online, createAt: d.createAt },
      });
      action = 'created';
    } else {
      target = await this.prisma.devices.update({
        where: { id: target.id },
        data: toInstallPointFields(d),
      });
    }

    // แถวอื่นของระบบเดิมที่เคยชี้มาจุดนี้ = แถวของกล่องตัวเก่าก่อน Swap — ปลดออก
    // ไม่งั้น snapshot ที่มาทีหลังของแถวเก่าจะ swap กล่องเก่ากลับมา
    await this.prisma.legacySyncMap.updateMany({
      where: {
        entity: 'device',
        targetId: target.id,
        legacyId: { not: d.deviceId },
        retired: false,
      },
      data: { retired: true },
    });

    const previousSerial = target.serial;
    if (previousSerial !== serial) {
      // assign() ปิด/เปิด assignment, ล้าง cache resolve และ emit device.changed (swapped) เอง
      const { assignment } = await this.assignments.assign(target.id, serial, SWAP_REASON);
      if (action === 'created') {
        // จุดติดตั้งใหม่: วันเริ่มติดตั้งจริงมาจากระบบเดิม ไม่ใช่เวลาที่ sync
        await this.prisma.deviceAssignments.update({
          where: { id: assignment.id },
          data: { startedAt: d.installDate ?? d.createAt },
        });
      }
      this.logger.log(
        `device ${d.staticName}: ${previousSerial ?? '(empty)'} → ${serial} (${action})`,
      );
    } else {
      await this.assignments.invalidate(serial);
      this.emitDevice(action, target);
    }

    await this.invalidateDeviceCache(previousSerial, serial);
    await this.remember('device', d.deviceId, target.id, d.updateAt);
    return 'applied';
  }

  /**
   * ระบบเดิมลบแถว device = กล่องนั้นถูกถอดออกจากจุดติดตั้ง
   * v2 ไม่ลบจุดติดตั้ง (log_days อ้างถึงอยู่) แค่ปิด assignment, ล้าง serial และตั้ง status=false
   * ถ้าจุดนั้นถูก Swap เป็นกล่องอื่นไปแล้ว ไม่ต้องทำอะไรกับจุดติดตั้ง
   */
  async deleteDevice(d: LegacyDeviceDeletedDto): Promise<SyncOutcome> {
    const gate = await this.gate('device', d.deviceId, d.updateAt);
    if (gate.outcome) return gate.outcome;

    const target = gate.map
      ? await this.prisma.devices.findUnique({ where: { id: gate.map.targetId } })
      : null;

    if (target && target.serial === d.id) {
      const updated = await this.prisma.$transaction(async (tx) => {
        await tx.deviceAssignments.updateMany({
          where: { deviceId: target.id, endedAt: null },
          data: { endedAt: d.updateAt },
        });
        return tx.devices.update({
          where: { id: target.id },
          data: { serial: null, status: false },
        });
      });
      await this.assignments.invalidate(d.id);
      await this.invalidateDeviceCache(d.id);
      this.emitDevice('updated', updated);
    }

    await this.remember('device', d.deviceId, target?.id ?? '', d.updateAt, true);
    return 'applied';
  }

  /**
   * ระบบเดิมเปลี่ยนกล่องที่จุด `staticName` (changeDevice) — จุดติดตั้งของ v2 ต้องอยู่ที่เดิมพร้อม
   * ประวัติทั้งหมด แล้วเปลี่ยนแค่กล่อง ส่วนกล่องเก่าย้ายไปจุดว่างที่กล่องใหม่เคยอยู่
   *
   * ทุกขั้นทำซ้ำได้ และเขียน map ของแถว `installed` เป็นขั้นสุดท้าย ถ้าล้มกลางทาง replay แล้วจบงานได้
   */
  async swapDevice(s: LegacyDeviceSwappedDto): Promise<SyncOutcome> {
    const { installed, removed, updateAt } = s;
    const gate = await this.gate('device', installed.deviceId, updateAt);
    if (gate.outcome) return gate.outcome;

    const site = await this.prisma.devices.findUnique({ where: { staticName: s.staticName } });
    if (!site) {
      // ไม่มีประวัติให้รักษา (ยังไม่เคย sync จุดนี้) — apply เป็น snapshot ธรรมดาได้
      await this.upsertDevice({ ...removed, updateAt });
      await this.upsertDevice({ ...installed, updateAt });
      return 'applied';
    }

    await this.upsertHardware(removed);
    await this.upsertHardware(installed);

    // ระบบเดิมลบ probe ของกล่องเก่าแล้วสร้างชุดใหม่ให้กล่องใหม่ แต่ใน v2 probe เป็นของจุดติดตั้ง
    // และ log เก่าอ้างถึงอยู่ จึงต้องตัด map เดิมก่อน event ลบจะมาถึง แถวใหม่จะ claim ตาม channel เอง
    const probes = await this.prisma.probes.findMany({ where: { deviceId: site.id } });
    await this.prisma.legacySyncMap.updateMany({
      where: {
        entity: 'probe',
        targetId: { in: probes.map((p) => p.id) },
        retired: false,
        // กัน replay จาก DLQ ไป retire probe ชุดใหม่ที่ apply หลังการสลับ
        legacyUpdatedAt: { lte: updateAt },
      },
      data: { retired: true },
    });

    // จุดว่างที่กล่องใหม่เคยอยู่ จะกลายเป็นที่อยู่ของกล่องเก่า
    let spare: Devices | null =
      gate.map && gate.map.targetId !== site.id
        ? await this.prisma.devices.findUnique({ where: { id: gate.map.targetId } })
        : null;
    spare ??= await this.prisma.devices.findUnique({ where: { staticName: removed.staticName } });
    spare ??= await this.prisma.devices.create({
      data: {
        ...toInstallPointFields(removed),
        online: removed.online,
        createAt: removed.createAt,
      },
    });

    // assign() ย้าย serial ออกจากจุดเดิมให้เอง จึงต้องใส่กล่องใหม่เข้าหน้างานก่อน
    await this.assignments.assign(site.id, installed.id, SWAP_REASON, undefined, updateAt);
    await this.assignments.assign(spare.id, removed.id, SWAP_REASON, undefined, updateAt);

    const updatedSpare = await this.prisma.devices.update({
      where: { id: spare.id },
      data: toInstallPointFields(removed),
    });
    const updatedSite = await this.prisma.devices.update({
      where: { id: site.id },
      data: toInstallPointFields(installed),
    });

    await this.prisma.legacySyncMap.updateMany({
      where: {
        entity: 'device',
        targetId: { in: [site.id, spare.id] },
        legacyId: { notIn: [installed.deviceId, removed.deviceId] },
        retired: false,
      },
      data: { retired: true },
    });
    await this.remember('device', removed.deviceId, spare.id, updateAt);
    await this.remember('device', installed.deviceId, site.id, updateAt);

    await this.invalidateDeviceCache(installed.id, removed.id);
    this.emitDevice('updated', updatedSite);
    this.emitDevice('updated', updatedSpare);
    this.logger.log(`device ${s.staticName}: swapped ${removed.id} → ${installed.id}`);
    return 'applied';
  }

  // ─── probe ────────────────────────────────────────────────────────────────

  async upsertProbe(p: LegacyProbeDto): Promise<SyncOutcome> {
    const gate = await this.gate('probe', p.id, p.updateAt);
    if (gate.outcome) return gate.outcome;

    const device = await this.requireDeviceBySerial(p.sn, `probe ${p.id}`);
    const existing = gate.map
      ? await this.prisma.probes.findUnique({ where: { id: gate.map.targetId } })
      : await this.prisma.probes.findUnique({
          where: { deviceId_channel: { deviceId: device.id, channel: p.channel } },
        });

    const probe = existing
      ? await this.prisma.probes.update({
          where: { id: existing.id },
          data: { ...toProbeFields(p), deviceId: device.id },
        })
      : await this.prisma.probes.create({
          data: { ...toProbeFields(p), deviceId: device.id, createAt: p.createAt },
        });

    if (!gate.map && existing) await this.retireOtherClaims('probe', probe.id, p.id);
    this.emitProbe(existing ? 'updated' : 'created', probe);
    await this.remember('probe', p.id, probe.id, p.updateAt);
    return 'applied';
  }

  /** ลบจริง — log_days.probe_id เป็น SET NULL และยังมี channel ดิบในคอลัมน์ `probe` ให้ fallback */
  async deleteProbe(d: LegacyDeletedDto): Promise<SyncOutcome> {
    const gate = await this.gate('probe', d.id, d.updateAt);
    if (gate.outcome) return gate.outcome;

    const probe = gate.map
      ? await this.prisma.probes.findUnique({ where: { id: gate.map.targetId } })
      : null;
    if (probe) {
      await this.prisma.probes.delete({ where: { id: probe.id } });
      this.emitProbe('deleted', probe);
    }
    await this.remember('probe', d.id, probe?.id ?? '', d.updateAt, true);
    return 'applied';
  }

  // ─── config ───────────────────────────────────────────────────────────────

  async upsertConfig(c: LegacyConfigDto): Promise<SyncOutcome> {
    const gate = await this.gate('config', c.id, c.updateAt);
    if (gate.outcome) return gate.outcome;

    const device = await this.requireDeviceBySerial(c.sn, `config ${c.id}`);
    const config = await this.prisma.configs.upsert({
      where: { deviceId: device.id },
      update: toConfigFields(c),
      create: { ...toConfigFields(c), deviceId: device.id, createAt: c.createAt },
    });
    if (!gate.map) await this.retireOtherClaims('config', config.id, c.id);
    await this.remember('config', c.id, config.id, c.updateAt);
    return 'applied';
  }

  async deleteConfig(d: LegacyDeletedDto): Promise<SyncOutcome> {
    return this.hardDelete('config', d, (id) => this.prisma.configs.deleteMany({ where: { id } }));
  }

  // ─── repair ───────────────────────────────────────────────────────────────

  async upsertRepair(r: LegacyRepairDto): Promise<SyncOutcome> {
    const gate = await this.gate('repair', r.id, r.updateAt);
    if (gate.outcome) return gate.outcome;

    const existing = gate.map
      ? await this.prisma.repairs.findUnique({ where: { id: gate.map.targetId } })
      : await this.prisma.repairs.findUnique({ where: { seq: r.seq } });

    const repair = existing
      ? await this.prisma.repairs.update({
          where: { id: existing.id },
          data: toRepairFields(r),
        })
      : await this.prisma.repairs.create({
          data: {
            ...toRepairFields(r),
            seq: r.seq,
            serial: await this.requireSerialByStaticName(r.devName, `repair ${r.id}`),
            createAt: r.createAt,
          },
        });

    if (!existing) await this.advanceRepairSequence();
    await this.remember('repair', r.id, repair.id, r.updateAt);
    return 'applied';
  }

  async deleteRepair(d: LegacyDeletedDto): Promise<SyncOutcome> {
    return this.hardDelete('repair', d, (id) => this.prisma.repairs.deleteMany({ where: { id } }));
  }

  // ─── warranty ─────────────────────────────────────────────────────────────

  async upsertWarranty(w: LegacyWarrantyDto): Promise<SyncOutcome> {
    const gate = await this.gate('warranty', w.id, w.updateAt);
    if (gate.outcome) return gate.outcome;

    let existing = gate.map
      ? await this.prisma.warranties.findUnique({ where: { id: gate.map.targetId } })
      : null;
    let serial: string | undefined;
    if (!existing) {
      serial = await this.requireSerialByStaticName(w.devName, `warranty ${w.id}`);
      existing = await this.findUnclaimedWarranty(serial, w);
    }

    const warranty = existing
      ? await this.prisma.warranties.update({
          where: { id: existing.id },
          data: toWarrantyFields(w),
        })
      : await this.prisma.warranties.create({
          data: { ...toWarrantyFields(w), serial: serial!, createAt: w.createAt },
        });

    await this.remember('warranty', w.id, warranty.id, w.updateAt);
    return 'applied';
  }

  async deleteWarranty(d: LegacyDeletedDto): Promise<SyncOutcome> {
    return this.hardDelete('warranty', d, (id) =>
      this.prisma.warranties.deleteMany({ where: { id } }),
    );
  }

  /**
   * แถวที่สคริปต์ migrate รุ่นแรกสร้างไว้ยังไม่มี map จึงจับคู่ด้วยคีย์ที่สคริปต์นั้นใช้กันซ้ำ
   * คีย์นี้ไม่ unique (ข้อมูลจริงมีประกันคนละใบที่ createAt ตรงกัน) จึงต้องข้ามแถวที่มีเจ้าของแล้ว
   */
  private async findUnclaimedWarranty(serial: string, w: LegacyWarrantyDto) {
    const candidates = await this.prisma.warranties.findMany({
      where: { serial, devName: w.devName, createAt: w.createAt },
    });
    if (!candidates.length) return null;
    const claims = await this.prisma.legacySyncMap.findMany({
      where: { entity: 'warranty', targetId: { in: candidates.map((c) => c.id) } },
    });
    const claimed = new Set(claims.map((c) => c.targetId));
    return candidates.find((c) => !claimed.has(c.id)) ?? null;
  }

  // ─── helpers ──────────────────────────────────────────────────────────────

  /** ตัดสิน LWW: คืน outcome เมื่อต้องข้าม และคืน map เดิม (ถ้ามี) เมื่อให้ apply ต่อ */
  private async gate(
    entity: LegacyEntity,
    legacyId: string,
    updateAt: Date,
  ): Promise<{ outcome?: SyncOutcome; map: LegacySyncMap | null }> {
    const map = await this.prisma.legacySyncMap.findUnique({
      where: { entity_legacyId: { entity, legacyId } },
    });
    if (map?.retired) {
      this.logger.debug(`skip ${entity} ${legacyId}: retired`);
      return { outcome: 'retired', map };
    }
    if (map && map.legacyUpdatedAt.getTime() >= updateAt.getTime()) {
      this.logger.debug(`skip ${entity} ${legacyId}: stale (${updateAt.toISOString()})`);
      return { outcome: 'stale', map };
    }
    return { map };
  }

  /**
   * แถว legacy ใหม่เข้ายึดแถว v2 ที่มีอยู่ (probe ตาม channel / config ตามจุดติดตั้ง) → ตัด map ของ
   * เจ้าของเดิม ไม่งั้น event ลบของแถวเดิมจะลบข้อมูลที่แถวใหม่ใช้อยู่
   */
  private async retireOtherClaims(
    entity: LegacyEntity,
    targetId: string,
    legacyId: string,
  ): Promise<void> {
    await this.prisma.legacySyncMap.updateMany({
      where: { entity, targetId, legacyId: { not: legacyId }, retired: false },
      data: { retired: true },
    });
  }

  /**
   * insert ที่ระบุ `seq` เองไม่ขยับ sequence ของ autoincrement — ไม่ขยับตามไว้ ใบซ่อมที่สร้างใน v2
   * หลัง cutover จะได้เลขซ้ำแล้วชน unique
   */
  private async advanceRepairSequence(): Promise<void> {
    await this.prisma.$executeRaw`
      SELECT setval(pg_get_serial_sequence('repairs', 'seq'), (SELECT max(seq) FROM repairs))`;
  }

  private async upsertHardware(d: LegacyDeviceDto): Promise<void> {
    await this.prisma.hardware.upsert({
      where: { serial: d.id },
      update: toHardwareFields(d),
      create: { serial: d.id, ...toHardwareFields(d), createAt: d.createAt },
    });
  }

  private async remember(
    entity: LegacyEntity,
    legacyId: string,
    targetId: string,
    legacyUpdatedAt: Date,
    retired = false,
  ): Promise<void> {
    await this.prisma.legacySyncMap.upsert({
      where: { entity_legacyId: { entity, legacyId } },
      update: { targetId, legacyUpdatedAt, retired },
      create: { entity, legacyId, targetId, legacyUpdatedAt, retired },
    });
  }

  private async hardDelete(
    entity: LegacyEntity,
    d: LegacyDeletedDto,
    remove: (targetId: string) => Promise<unknown>,
  ): Promise<SyncOutcome> {
    const gate = await this.gate(entity, d.id, d.updateAt);
    if (gate.outcome) return gate.outcome;
    if (gate.map) await remove(gate.map.targetId);
    await this.remember(entity, d.id, gate.map?.targetId ?? '', d.updateAt, true);
    return 'applied';
  }

  /** probe/config ของระบบเดิมผูกกับ serial ของกล่อง → จุดติดตั้งที่กล่องนั้นติดอยู่ตอนนี้ */
  private async requireDeviceBySerial(serial: string, what: string): Promise<Devices> {
    const device = await this.prisma.devices.findUnique({ where: { serial } });
    if (!device) {
      throw new LegacyReferenceMissingError(`${what}: no install point holds serial ${serial}`);
    }
    return device;
  }

  /** repair/warranty ของระบบเดิมผูกกับชื่อจุดติดตั้ง → serial ของกล่องที่ติดอยู่ตอนนี้ */
  private async requireSerialByStaticName(staticName: string, what: string): Promise<string> {
    const device = await this.prisma.devices.findUnique({
      where: { staticName },
      select: { serial: true },
    });
    if (!device?.serial) {
      throw new LegacyReferenceMissingError(`${what}: no box installed at ${staticName}`);
    }
    return device.serial;
  }

  private async invalidateDeviceCache(...serials: (string | null)[]): Promise<void> {
    await Promise.all(
      serials.filter((s): s is string => !!s).map((s) => this.redis.del(deviceOneKey(s))),
    );
    await this.redis.delByPattern(`${DEVICE_ALL_KEY_PREFIX}:*`);
  }

  private emitDevice(action: DeviceChangeAction, device: Devices): void {
    this.safeEmit(AppEvents.DEVICE_CHANGED, () => buildDeviceChangedEvent(action, device));
  }

  private emitProbe(
    action: ProbeChangeAction,
    probe: Parameters<typeof buildProbeChangedEvent>[1],
  ) {
    this.safeEmit(AppEvents.PROBE_CHANGED, () => buildProbeChangedEvent(action, probe));
  }

  /** listener ที่พังต้องไม่ทำให้ message ที่เขียน DB ไปแล้วถูก nack เข้า DLQ */
  private safeEmit(event: string, build: () => unknown): void {
    try {
      this.events.emit(event, build());
    } catch (err) {
      this.logger.warn(`emit ${event} ล้มเหลว: ${(err as Error).message}`);
    }
  }
}
