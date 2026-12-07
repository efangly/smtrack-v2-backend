# Legacy sync contract (ระบบเดิม → SMtrack v2)

สัญญาระหว่างระบบเดิม (smtrack-device / smtrack-log) ซึ่งเป็นฝั่ง **publish** กับ v2 ซึ่งเป็นฝั่ง **consume**
ใช้ช่วงรันคู่ขนานก่อน cutover เท่านั้น เหตุผลของการออกแบบอยู่ใน [ADR-0007](./adr/0007-legacy-sync-one-way-via-rabbitmq-snapshots.md) และ
[ADR-0008](./adr/0008-legacy-sync-outbox-relay.md)
และคำศัพท์อยู่ใน `CONTEXT.md` (Legacy sync, Backfill, Cutover, Reconciliation)

- ทิศทางเดียว: ระบบเดิม → v2 เท่านั้น v2 ไม่ส่งอะไรกลับ
- ช่องทางเดียว: RabbitMQ ของ v2 ระบบเดิมไม่ต้องรู้จัก DB ของ v2
- metadata ส่งโดย **relay** ที่อ่านตาราง `legacy_outbox` ใน DB ของ `smtrack-device-service` (§4)
  ส่วน runtime event ส่งโดย service ของระบบเดิมเอง (§3)
- แอป v2 ไม่อ่าน DB ของระบบเดิม (งาน backfill และ reconciliation อ่านแบบ read-only ได้)

## 1. Broker และ exchange

| | ค่า |
|---|---|
| Broker | RabbitMQ ของ v2 (`RABBITMQ_URL` ฝั่ง v2 — ขอ user แยกที่มีสิทธิ์ publish เข้า exchange นี้เท่านั้น) |
| Exchange | `legacy.sync` (type `topic`, durable) |
| Routing key | เท่ากับ `pattern` ของ message (เช่น `legacy.device.upserted`, `device-log`) |
| Delivery | `persistent: true` (deliveryMode 2) และแนะนำให้ใช้ publisher confirms |

⚠️ **ห้าม** consume จาก queue ใดของ v2 ถ้าสอง consumer อ่าน queue เดียวกัน RabbitMQ จะแบ่ง message กัน
แต่ละฝั่งจะได้ไปแค่บางส่วน

ฝั่ง v2 bind queue `legacy_sync_queue` เข้ากับ exchange ด้วย routing key `#` และประมวลผลตามลำดับเท่านั้น
ถ้าข้อความ `legacy.*` ประมวลผลไม่ได้ v2 จะ **หยุดรอที่ข้อความนั้น** (requeue + backoff 1 ถึง 30 วินาที)
ไม่ข้ามไปข้อความถัดไป เมื่อต้นเหตุหายจะทำต่อเอง

> เหตุผล (ทดสอบกับ Postgres และ RabbitMQ จริง): ถ้าข้อความ swap เข้า DLQ แต่ข้อความถัดไปทำต่อ
> จุดติดตั้งถูกเปลี่ยนเป็นชื่อสุ่ม และ probe ถูกลบจน `probe_id` ของ log เก่าเป็น NULL
> **replay swap ตามหลังกู้ประวัติคืนไม่ได้** และการเทียบ metadata ยังขึ้นว่าตรงกัน

`legacy_sync_dlq` จึงรับเฉพาะ pattern ที่ v2 ไม่มี handler (เช่น v2 รุ่นเก่ากว่า relay — ต้อง deploy v2 ก่อนเสมอ)
และข้อความที่คนสั่งข้าม

## 2. Envelope

body เป็น JSON ตามรูปแบบของ NestJS RMQ transport:

```json
{ "pattern": "legacy.device.upserted", "data": { ...แถวของระบบเดิม... } }
```

ถ้าระบบเดิมเป็น NestJS ให้ใช้ `ClientProxy.emit(pattern, data)` กับ client ที่ตั้ง `exchange: 'legacy.sync'`
และ `exchangeType: 'topic'` ซึ่ง Nest จะประกอบ envelope ให้เอง
ส่วนวันที่ทุก field ให้ส่งเป็น ISO-8601 string

## 3. Runtime events (ส่งตรงเข้า queue ของ v2)

service ของระบบเดิม publish เข้า queue ของ v2 โดยตรง (ตัวแปร `RABBITMQ_V2`) ไม่ผ่าน exchange `legacy.sync`

⚠️ **ตรวจก่อนเริ่ม:** `RABBITMQ_V2` ต้องเป็นคนละ broker หรือคนละ vhost กับ `RABBITMQ` ของระบบเดิม เพราะมี
`log_queue` ชื่อเดียวกันทั้งสองฝั่ง ถ้าใช้ร่วมกัน v2 กับ `insert-log` จะแบ่ง message กัน และ event อื่นของระบบเดิม
(เช่น `history`) จะถูก v2 ปฏิเสธเข้า DLQ

| pattern | ผู้ส่ง | queue | ไปที่ |
|---|---|---|---|
| `device-log` | `smtrack-insert-log` | `log_queue` | `TelemetryService.ingest()` |
| `device-notification` | `smtrack-insert-notification` | `log_queue` | `NotificationService.create()` |
| `device-online` / `device-offline` | `smtrack-device-service` | `device_online_queue` | `DeviceService.setOnline()` |

- `device-log` ต้องมี `serial` และ **`sendTime`** (เวลาที่กล่องวัด) และเป็น idempotent ตาม `(serial, probe, sendTime)`
  ถ้าไม่ส่ง `sendTime` v2 จะใช้เวลาที่รับ ทำให้กันซ้ำไม่ได้และเวลาผิด
- `device-notification` คือ `{ sourceId, serial, message, detail, createAt }` เมื่อมีทั้ง `sourceId` และ `createAt`
  v2 จะกันแถวซ้ำและไม่ fan-out ซ้ำ ผู้ส่งรุ่นเก่าที่ไม่ส่งสองค่านี้ยังรับได้แต่กันซ้ำไม่ได้
- เวลาของ log และ notification จากระบบเดิมเป็นเวลาไทย v2 ตัด timezone ที่ติดมาแล้วตีความเป็น `+07:00`
- `device-online` / `device-offline` คือ `{ "serial" }` ไม่มีเวลาต้นทาง และใช้กับกล่องที่ยังไม่ถูกติดตั้งไม่ได้
- queue ทั้งสองไม่มี dead-letter ในตัว ต้องตั้งด้วย broker policy (`legacy-sync:setup` พิมพ์คำสั่งให้)
  ไม่อย่างนั้น message ที่ประมวลผลไม่ได้จะหาย

## 4. Metadata snapshots

ทุกครั้งที่แถวถูกสร้างหรือแก้ไข ให้ส่ง **ทั้งแถวตาม schema ของระบบเดิม** ไม่ใช่เฉพาะ field ที่เปลี่ยน
ใน production ผู้ส่งคือ trigger ใน `legacy-relay/sql/01-install.sql` กับ relay (`node dist/cli/legacy-relay`)

- trigger เก็บแถวลง `legacy_outbox` ใน transaction เดียวกับการเขียน จึงจับได้ทุกทางที่เขียน DB รวมถึง cascade
- ข้าม update ของ `Devices` ที่เปลี่ยนแค่ `online`, `updateAt`, `hospitalName`, `wardName`
- relay ส่งทีละ transaction ของต้นทาง และลบแถวหลัง broker ยืนยันว่าเข้า queue แล้ว (at-least-once)

env ของ relay: `LEGACY_RELAY_DATABASE_URL` (user ที่มีสิทธิ์ `SELECT, DELETE` บน `legacy_outbox` เท่านั้น),
`LEGACY_RELAY_RABBITMQ_URL`, `RABBITMQ_LEGACY_EXCHANGE`, `LEGACY_RELAY_POLL_MS`

| pattern | ตารางระบบเดิม | PK (`legacyId`) | field ที่ v2 ใช้อ้างอิง |
|---|---|---|---|
| `legacy.device.upserted` | `Devices` | `deviceId` | `id` (= serial ของกล่อง), `staticName`, `hospital` (= tenantId), `ward` (= departmentId) |
| `legacy.probe.upserted` | `Probes` | `id` | `sn` (serial), `channel` |
| `legacy.config.upserted` | `Configs` | `id` | `sn` (serial) |
| `legacy.repair.upserted` | `Repairs` | `id` | `seq`, `devName` (= staticName) |
| `legacy.warranty.upserted` | `Warranties` | `id` | `devName` (= staticName) |

field ทั้งหมดที่รับอยู่ใน `src/legacy-sync/dto/legacy-snapshot.dto.ts` ถ้าส่ง field ที่ไม่ได้ประกาศไว้ v2 จะตัดทิ้งเงียบ ๆ
ถ้าขาด field ที่บังคับหรือชนิดข้อมูลผิด คิวจะหยุดรอที่ message นั้น (ดู §1 และ §6)

**ต้องมี `createAt` และ `updateAt` เสมอ** — v2 ตัดสินแบบ last-writer-wins ด้วย `updateAt`
snapshot ที่ `updateAt` ไม่ใหม่กว่าแถวที่ apply ไปแล้วจะถูกข้าม

`updateAt` ใน message คือ **เวลาที่ outbox บันทึกการเปลี่ยนแปลง** ไม่ใช่คอลัมน์ `updateAt` ของระบบเดิม
เพราะคอลัมน์นั้นปนกันสองแบบ (บางจุดเป็นเวลาไทยที่เก็บเสมือน UTC บางจุดเป็น UTC จริง) การแก้ที่ใหม่กว่าจึงอาจดูเก่ากว่า
ส่วน timestamp อื่น relay ใส่ timezone ตามที่มาของค่า: `createAt` เป็นเวลาไทย (`dateFormat`) ได้ `+07:00`
ส่วน `installDate` และ `Warranties.expire` เป็น UTC อยู่แล้วได้ `Z`

### การลบ

| pattern | data |
|---|---|
| `legacy.device.deleted` | `{ "deviceId": "<PK>", "id": "<serial>", "updateAt": "<เวลาที่ลบ>" }` |
| `legacy.probe.deleted` / `legacy.config.deleted` / `legacy.repair.deleted` / `legacy.warranty.deleted` | `{ "id": "<PK>", "updateAt": "<เวลาที่ลบ>" }` |

ผลฝั่ง v2:
- **device**: ไม่ลบจุดติดตั้ง (log อ้างถึงอยู่) แต่ปิด assignment ของกล่อง ล้าง serial และตั้ง `status=false`
  ถ้าจุดนั้นมีกล่องอื่นติดอยู่แล้ว (ถูก Swap ไปก่อน) จะไม่ทำอะไรกับจุดติดตั้ง
- **probe**: ลบจริง โดย log ยังอยู่ครบ (`probe_id` ถูกตั้งเป็น NULL และยังมี channel ดิบเก็บไว้)
- **config / repair / warranty**: ลบจริง

แถวที่ลบไปแล้วจะไม่ถูกสร้างกลับ ถึงมี snapshot ของ PK เดิมมาทีหลังก็จะถูกข้าม

### การเปลี่ยนกล่อง (Swap)

`changeDevice` ของระบบเดิมไม่ได้สร้างแถวใหม่ แต่ย้าย `staticName` และค่าของจุดติดตั้ง **ข้ามแถวสองแถว**
(หนึ่งแถวคือหนึ่งกล่อง) ใน transaction เดียว snapshot รายแถวแสดงเหตุการณ์นี้ไม่ได้ (ดู ADR-0008)
เมื่อ relay เห็น `staticName` ย้ายจากแถว A ไปแถว B จะส่ง message เดียวแทน device upsert สองรายการ
และส่ง **ก่อน** event อื่นของ transaction นั้น

| pattern | data |
|---|---|
| `legacy.device.swapped` | `{ "staticName", "removed": <แถว A หลังสลับ>, "installed": <แถว B หลังสลับ>, "updateAt" }` |

ผลฝั่ง v2:
- จุดติดตั้ง `staticName` อยู่ที่เดิมพร้อมประวัติ เปลี่ยนเป็นกล่องของ B ด้วยเวลา `updateAt`
- กล่องของ A ย้ายไปจุดว่างที่ B เคยอยู่ (ถ้าไม่มีจะสร้างให้)
- probe เป็นของจุดติดตั้ง: v2 ปลด map เดิมก่อน event ลบของระบบเดิมจะมาถึง แล้ว probe ชุดใหม่ของ B
  จะรับช่วงตาม channel เดิม `probe_id` ของ log เก่าจึงยังอยู่
- เมื่อแถว probe หรือ config ใหม่รับช่วงแถว v2 เดิม การลบแถวเก่าที่มาทีหลังจะไม่มีผล

การแก้ `staticName` ธรรมดาในแถวเดียวยังเป็น `legacy.device.upserted`
แถวใหม่ที่ใช้ `staticName` เดิมด้วย serial ใหม่ v2 ยังรับเป็น Swap และข้าม snapshot ของแถวเก่าที่มาทีหลัง

probe ต้องมาหลัง device ของ serial นั้น (relay รักษาลำดับให้) ถ้าสลับลำดับ คิวจะหยุดรอที่ probe นั้น

## 5. ลำดับการเริ่ม sync

### ก่อนเริ่ม: v2 บน DB ใหม่

- สร้าง DB ว่าง (TimescaleDB) แล้ว `npx prisma migrate deploy` โหลด metadata ด้วย snapshot ในข้อ 4 เท่านั้น
  **ไม่ใช้ `legacy-backfill` ร่วมด้วย** ส่วน log และ notification เริ่มเก็บใหม่
- **มี v2 ได้ชุดเดียวต่อ broker/vhost** ถ้า v2 รุ่นเก่ายัง consume `log_queue` และ `device_online_queue` อยู่
  สองชุดจะแบ่ง message กัน ต้องหยุดรุ่นเก่าก่อน หรือใช้ vhost ใหม่แล้วเปลี่ยน `RABBITMQ_V2` ของระบบเดิม
- Redis ต้องไม่ใช้ key ร่วมกับรุ่นเก่า (คนละ DB index หรือ flush ก่อน) เพราะ cache ผูกกับ id ของ DB เดิม
- ข้อมูลที่มีเฉพาะใน v2 เดิม (partner API key, user audit, firmware) ไม่ถูกย้ายโดย sync
- DB ใหม่ยังมี retention 6 เดือนของ `log_days` ต้องตั้ง archive ตาม `docs/archive-operations.md` ก่อนครบกำหนด
- probe สองตัวใน channel เดียวกันของกล่องเดียว v2 เก็บได้ตัวเดียว (ตัวที่ apply ทีหลัง) ให้แก้ในระบบเดิม
  ก่อน snapshot และการลบตัวที่ v2 ถืออยู่ทีหลังจะลบ probe ของช่องนั้นใน v2

1. **deploy v2** พร้อม `NOTIFICATION_PUSH_ENABLED=false` (ระบบเดิมยังเป็นผู้ push ถ้า v2 push ด้วยผู้ใช้จะได้ซ้ำ)
2. **สร้าง queue**: `node dist/cli/legacy-sync-setup` แล้วรันคำสั่ง `rabbitmqctl set_policy` ที่พิมพ์ออกมา
   (policy มีผลได้ทีละหนึ่งต่อ queue ถ้า queue มี policy อยู่แล้วต้องรวมเป็นอันเดียว)
3. **ติดตั้ง outbox** บน DB ของ device-service: `01-install.sql` แล้วสร้าง user ของ relay ตามท้ายไฟล์
4. **snapshot แรก**: `02-snapshot.sql` — ระหว่างนี้ห้ามใช้ฟังก์ชันเปลี่ยนกล่อง
5. **เปิด relay และ consume**: รัน relay และตั้ง `LEGACY_SYNC_ENABLED=true` รอจน outbox และ queue ว่าง
6. **replay DLQ ของ runtime** (log ของ serial ที่ metadata ยังมาไม่ถึง): `node dist/cli/legacy-dlq replay log_queue`
7. **deploy `smtrack-insert-notification`** รุ่นที่ส่ง `sourceId` และ `createAt`
8. **Backfill ประวัติ** และ reconciliation รายวันจนถึง cutover

> `legacy-backfill` เป็นทางเดิมที่ใช้ `updateAt` ของระบบเดิม **ห้ามใช้ร่วมกับ relay** เพราะเป็นนาฬิกาคนละชุด
> ให้ใช้ `02-snapshot.sql` แทน (รันซ้ำเพื่อซ่อมข้อมูลได้ แต่ไม่ครอบคลุมการลบ)
>
> ⚠️ ยังไม่พร้อมใช้: backfill ประวัติ log/notification รอผลตรวจกฎเวลาบนข้อมูลจริง ห้ามใช้ SQL copy ตรง ๆ
> จนกว่าจะยืนยันว่าเวลาตรงกับแถว live

### เติม log ย้อนหลัง (เมื่อ v2 รับ log ไม่ครบ)

เช่น มี consumer ตัวอื่นแย่ง `log_queue` ทำให้ v2 ได้ log ไม่ครบ หลังหยุดตัวนั้นแล้วเติมด้วย
`node dist/cli/legacy-log-backfill --from=YYYY-MM-DD [--to=YYYY-MM-DD] [--dry-run] [--concurrency=8]`

- ช่วงเป็นวัน UTC `[from, to)` ไม่รวมวันนี้ อ่านอย่างเดียวจาก `SOURCE_LOG_DATABASE_URL` (smtrack-log)
- เติมเฉพาะ (serial, วัน) ที่ v2 มีน้อยกว่าระบบเดิม เขียนผ่าน `TelemetryService.ingest()` ตัวเดียวกับทางรับสด
  เวลาจึงตรงกับแถว live และแถวซ้ำ `(serial, probe, sendTime)` ถูกข้าม — รันซ้ำได้ปลอดภัย
- `--dry-run` นับอย่างเดียว ตอนจบนับเทียบอีกรอบ exit 1 ถ้ายังขาด
- ประทับจุดติดตั้งตามจุดปัจจุบันของกล่อง ถ้ากล่องถูกเปลี่ยนจุดในช่วงที่เติม ให้ตรวจก่อน
- ไม่เติม notification และสถานะ online (สถานะเดินตามข้อความถัดไปของเครื่องเอง)

### เติมแจ้งเตือนย้อนหลัง

`node dist/cli/legacy-notification-backfill --from=2026-12-05T15:10:49Z [--to=...] [--dry-run] [--concurrency=8]`

- ช่วงเป็นเวลา UTC `[from, to)` อ่านอย่างเดียวจาก `SOURCE_LOG_DATABASE_URL` เติมเฉพาะแถวที่ v2 ยังไม่มี `source_id` นั้น
  (กันซ้ำด้วย `(source_id, create_at)` เหมือนทางรับสด) รันซ้ำได้ปลอดภัย
- **แถวที่ v2 รับไว้ก่อนที่ต้นทางจะส่ง `sourceId` มี `source_id` เป็น NULL** จับคู่ไม่ได้ ถ้าช่วงที่เลือกทับแถวแบบนั้นจะซ้ำ
  ให้ตั้ง `--from` หลังแถวสุดท้ายที่ `source_id IS NULL` และดูผล `--dry-run` ก่อน
- ไม่ fan-out MQTT/SSE/FCM และไม่พิมพ์ข้อความแจ้งเตือนออก log

## 6. การตรวจความครบถ้วน

- **DLQ**: `node dist/cli/legacy-dlq` แสดงจำนวนค้างของ DLQ ทั้งหมดและ exit 1 ถ้ามีค้าง (ใช้ alert ของ CronJob ที่ Failed)
  queue runtime: แก้สาเหตุแล้ว `node dist/cli/legacy-dlq replay <queue>` ส่วน legacy sync ไม่อนุญาตให้ replay
- **คิว sync ค้าง**: ตั้ง alert ที่ `smtrack_rmq_messages_total{queue="legacy_sync_queue",status="error"}` ที่เพิ่มขึ้น
  หรือ log `queue หยุดรอที่ข้อความนี้` — คำสั่ง `legacy-dlq` มองไม่เห็นข้อความที่ consumer ถือค้างอยู่
  - ปกติให้แก้ต้นเหตุ (ข้อมูล, โค้ด, DB) แล้วคิวจะเดินต่อเอง
  - ถ้าจำเป็นต้องข้าม: หยุด v2 ทุก replica หรือปิด `LEGACY_SYNC_ENABLED` → `node dist/cli/legacy-dlq skip`
    (ย้ายข้อความหัวคิวไปเก็บใน DLQ) → เปิดกลับ → ตรวจข้อมูลเทียบระบบเดิม
    **ห้ามข้าม `legacy.device.swapped`** เพราะข้อความถัดไปจะทำให้ประวัติของจุดติดตั้งเสียหายถาวร
- **Queue depth** และจำนวนแถวใน `legacy_outbox` ควรอยู่ใกล้ 0 (relay พิมพ์จำนวนค้างทุกนาที)
- **Reconciliation** (`node dist/cli/legacy-reconcile [--days=N] [--skip-logs]`) อ่านอย่างเดียว
  - env: `SOURCE_DATABASE_URL` (DB ของ device-service ใช้ user ที่ `SELECT` ได้เฉพาะ `Devices`, `Probes`,
    `Configs`, `Repairs`, `Warranties`), `SOURCE_LOG_DATABASE_URL` (DB ของ log-service), `DATABASE_URL`
    ถ้าไม่มี DB log ให้ระบุ `--skip-logs` ซึ่งยังใช้เป็นเกณฑ์ cutover ไม่ได้
  - **metadata:** เทียบเนื้อหาทุก field ที่ sync ด้วย mapper ตัวเดียวกับ consumer รายงานเฉพาะชื่อ field ไม่พิมพ์ค่า
  - **ประวัติ:** ตรวจเฉพาะข้อมูลใน v2 บนตารางหลัก (ไม่รวม archive) และ scan ทั้งตาราง
    - log/notification ที่ `probe_id` เป็น NULL แต่จุดนั้นมี probe ช่องเดิม = error
      ถ้าไม่มีช่องนั้นแล้ว = warn (อาจเป็นการลบ probe ตามปกติ)
    - log ที่รับหลังกล่องถูกถอดจากจุดนั้นเกิน 1 นาที หรือกล่องไม่เคยอยู่จุดนั้น = error
    - **metadata ตรงไม่ได้แปลว่าประวัติไม่เสีย** กรณีข้าม swap แล้วส่งตามหลัง metadata ขึ้น 0 error
      แต่ข้อตรวจประวัติยังขึ้น error
  - `error` ทำให้ exit 1 ส่วน `warn` เกิดได้ตามการออกแบบ เช่น จุดว่าง, probe ที่ v2 สร้างจาก log, `online`
  - ความต่างของข้อมูลที่เพิ่งเปลี่ยนอาจเป็นแค่ sync ยังไปไม่ถึง ให้รันซ้ำก่อนสรุป
  - error ของประวัติ **ไม่หายเอง** และยังไม่มีเครื่องมือซ่อม ต้องตรวจสาเหตุแล้วแก้ข้อมูลใน v2
  - การเสียหายที่ไม่ทิ้งร่องรอยสองแบบข้างต้นจะตรวจไม่พบ เช่น sync ช้าไม่ถึง 1 นาที
  - **จำนวน log รายวัน:** จัดวันตาม UTC โดยลบ 7 ชั่วโมงจาก `sendTime` ของระบบเดิม (เป็นเวลาไทย) และนับ
    `(probe, sendTime)` ที่ไม่ซ้ำทั้งสองฝั่ง รายงานเฉพาะกรณีที่ v2 น้อยกว่า ยังไม่เทียบจำนวน notification
    log ที่กล่องเก็บไว้แล้วส่งตามหลังอาจทำให้วันที่จบแล้วมีจำนวนเปลี่ยนได้ ให้รันซ้ำก่อนสรุป
- เกณฑ์ก่อน cutover: reconciliation ไม่มี error 3 วันติดต่อกัน

## 7. Cutover และสิ้นสุด sync

cutover ทำครั้งเดียวสำหรับทุก tenant
1. ชี้กล่องและแอปทั้งหมดมาที่ v2
2. รอ queue ของระบบเดิม, `legacy_outbox` และ `legacy_sync_queue` ว่าง แล้วรัน reconciliation รอบสุดท้าย
3. หยุด relay **ก่อน** แล้วจึงรัน `99-uninstall.sql` (ถอนขณะ relay ทำงาน relay จะ exit และถูก restart วน), หยุดระบบเดิม, ตั้ง `LEGACY_SYNC_ENABLED=false` และตรวจว่าไม่มีอะไรส่งเข้า v2 แล้ว
   จากนั้นจึงตั้ง `NOTIFICATION_PUSH_ENABLED=true` (backlog ต้องว่างก่อน)
4. ลบ exchange, queue, DLQ และ policy ออก จากนั้นลบ `src/legacy-sync/`, `src/legacy-relay/`, `legacy-relay/`,
   CLI `legacy-*` และตาราง `legacy_sync_map` ใน PR ถัดไป

## นอกขอบเขตของสัญญานี้

- **Firmwares**: ไฟล์ firmware ไม่ได้ส่งผ่าน queue ให้ใช้ `npm run migrate:firmware` ซ้ำก่อน cutover
- **รูป `positionPic`**: sync ไปแค่ URL เดิม ส่วนไฟล์จะ copy ทีเดียวตอน cutover
- **Audit / partner key**: ไม่ sync
