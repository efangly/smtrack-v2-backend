# แผน: ย้าย SMtrack v2 backend จาก NestJS + Prisma ไป Go Fiber + GORM

## Context

ต้องการเปลี่ยน stack ของ backend v2 เป็น Go โดย **ย้ายก่อน cutover** ใช้โครงสร้าง **hexagonal ตาม `../auth`** และ **API ต้องเหมือนเดิมทุกอย่าง** (dashboard และ mobile app ไม่ต้องแก้) งาน feature เดิม (สั่งงานเครื่องทางไกล) พักไว้

ผลที่ต้องยอมรับ: cutover จะเลื่อนออกไปจนกว่า Go จะผ่านการเทียบครบ

## ขอบเขต

โค้ด TypeScript ที่ไม่รวม test มีราว 13,000 บรรทัด

| ส่วน | ทำอย่างไร |
|---|---|
| API, MQTT, RabbitMQ consumer, SSE, archive และ archive-job | เขียนใหม่เป็น Go |
| `legacy-sync`, CLI ของ legacy, `legacy-relay`, `scripts/migrate-legacy` (ราว 3,000+ บรรทัด) | **ไม่ port** ให้รันเป็น Node ต่อจนถึง cutover แล้วลบ |

เหตุผลที่ไม่ port: เป็นของชั่วคราว และมีบทเรียนเรื่องลำดับ message ที่พลาดแล้วข้อมูลเสียถาวร (ADR-0008)

เงื่อนไขของการรันคู่ (Node เป็น legacy worker, Go เป็นตัวหลัก):
- เพิ่ม env `APP_ROLE=legacy-worker` ใน `src/main.ts` ให้ต่อแค่ legacy sync queue ไม่ต่อ MQTT และ queue อื่น
- ห้ามเปลี่ยน schema จนกว่าจะ cutover เว้นแต่ตรวจกับ worker แล้ว
- Go ต้องใช้ Redis key ชื่อเดียวกับเดิม เพราะ worker ลบ cache ด้วย key เหล่านั้น (`deviceOneKey`, `DEVICE_ALL_KEY_PREFIX` ฯลฯ)
- SSE เป็น in-process ข้อมูลที่เข้าทาง worker จะไม่เด้งสดบน dashboard ของ v2 ช่วงรันคู่ (ผู้ใช้จริงยังอยู่ระบบเดิม)

## โครงสร้าง (โฟลเดอร์ `go/` ใน repo นี้)

```
go/
  cmd/{server,archive-job}/
  internal/core/{domain,ports,services}/       # ไม่ import Fiber/GORM, บังคับด้วย arch_test แบบ auth
  internal/adapters/driving/{http,mqtt,rabbitmq}/
  internal/adapters/driven/{database,cache,messaging,storage,eventbus}/
  migrations/                                  # goose
```

ไม่วาง Go ไว้ที่ root เพราะ `go test ./...` จะเดินเข้า `node_modules` ย้ายขึ้น root หลังลบ TypeScript

**Library:** Fiber v3, GORM + pgx, goose, validator v10, golang-jwt v5, amqp091-go, go-redis v9, minio-go v7, testify (ตาม `auth`), paho.mqtt.golang (ตาม `foam`), OpenTelemetry

## ขั้นตอน

### 0. เตรียม
- commit งานเฟส 0-1 ที่ค้างอยู่ (สิทธิ์ firmware, checksum, device-diag) ลง branch เพื่อให้รวมใน parity
- หยุดเพิ่ม feature ใน TypeScript ระหว่างย้าย
- **ทำ contract test แบบ black-box:** ดัดแปลง `test/*.e2e-spec.ts` ให้ยิง server ที่รันอยู่ (`BASE_URL` + DB, broker จริงใน container) แทนการ boot Nest ในตัว ต้องเขียวกับ Nest ก่อน แล้วใช้ชุดเดียวกันวัด Go
- เก็บ golden response ของทุก endpoint รวมกรณี error

**สถานะ (2026-12-29):** ขั้น 0 เสร็จแล้ว NestJS ผ่าน 194 ข้อ และ golden ครบ 71 route — วิธีรันอยู่ที่ [test/blackbox/README.md](../test/blackbox/README.md)

ขั้น 1 เสร็จแล้ว (โครงใน [go/](../go/README.md)) เปลี่ยนจากแผนข้อเดียว: goose มีหนึ่งไฟล์ต่อหนึ่ง Prisma migration แทน baseline ก้อนเดียว เพื่อรับช่วง DB ที่ลง migration ไม่ครบได้

### 1. โครง
config, logger, envelope ของ response และ error, JWT + `AccessScope` + product access, health, OTel, Dockerfile, CI job ของ Go
- goose baseline มาจาก schema ปัจจุบันรวม hypertable และ retention ถ้า DB มี `_prisma_migrations` อยู่แล้วให้ถือว่า baseline ลงแล้ว **ห้ามใช้ GORM AutoMigrate**
- GORM model ของทุกตาราง

### 2. จัดการอุปกรณ์ (REST)
device (รวมรูปและ swap/assignment), probe, config, repair, warranty, firmware, adjust, audit, user-audit พร้อม event bus ในโปรเซสแทน `EventEmitter2`

### 3. ทางรับข้อมูลและ real-time
telemetry ingest (MQTT, HTTP, RabbitMQ), device online/offline, notification + fan-out (MQTT, SSE, `fcm-push`), SSE, device-diag

**สถานะ:** ขั้น 3 เสร็จแล้ว (ดู [go/README.md](../go/README.md)) เทสที่ยังไม่ผ่านเป็น route ของขั้น 4 ทั้งหมด

### 4. รายงานและ archive
graph, logday, mobile, archive export/restore, restored window, `archive-job`

**สถานะ:** ขั้น 4 เสร็จแล้ว contract test ผ่านทั้งชุด (194 ข้อ, golden 101) และไฟล์ archive ตรงกับของ Node

### 5. สลับ

ขั้นตอนจริง: [go-switch-runbook](./go-switch-runbook.md)
1. contract test เขียวทั้งชุด และ load test ทาง ingest
2. deploy Go แทน v2, เปลี่ยน Node เป็น legacy worker, ล้าง cache ใน Redis DB ของ v2
3. รัน reconciliation ให้ผ่านตามเกณฑ์เดิม (3 วันติด) แล้วจึง cutover
4. หลัง cutover: ลบ TypeScript และ Prisma, ย้าย `go/` ขึ้น root, เขียน `CLAUDE.md` ใหม่

**Rollback ก่อน cutover:** สลับกลับ image Nest ได้ เพราะใช้ DB เดียวกันและ schema ไม่เปลี่ยน

## จุดที่ต้องระวัง

**GORM / DB**
- Prisma สร้าง `id` (uuid) และ `updateAt` ฝั่ง app ไม่ใช่ DB ต้องทำเองใน Go
- คอลัมน์เวลาเป็น `timestamp` ไม่มี zone เก็บ UTC ต้องบังคับ UTC ทั้ง connection และ `NowFunc`
- GORM ข้าม zero value เมื่อมี default (`false`, `0`) ให้ใช้ pointer หรือไม่ใส่ default tag
- hypertable มี PK รวมคอลัมน์เวลา และ insert ซ้ำต้องจับ SQLSTATE 23505 แบบเดียวกับ `TelemetryService.ingest()`
- archive ใช้ `COPY` และ `FOR UPDATE` ให้ใช้ pgx ตรง และอ่านไฟล์ archive เดิมได้ (ลำดับคอลัมน์ใน `src/backup/archive-tables.ts`)

**HTTP**
- envelope และข้อความ error ตาม `response.interceptor.ts` และ `http-exception.filter.ts` รวมกรณี 202 + `Retry-After`
- เวลาใน JSON เป็น `2026-01-01T00:00:00.000Z` (ค่าเริ่มต้นของ Go ไม่ตรง)
- `null` กับการไม่มี field ต้องตรงเดิม
- validation: ตัด field เกิน, แปลงชนิดใน query และ multipart, กติกาเวลาไทยใน `normalizeToUtcIso`
- SSE: ชื่อ event, heartbeat, token ทาง query, ไม่บีบอัด

**Messaging**
- RabbitMQ ของ Nest ห่อ message เป็น `{"pattern","data"}` ทั้งรับและส่ง (`fcm-service` อ่านรูปนี้อยู่)
- ack/nack, retry และ redaction ตาม `src/consumer/rmq-ack.util.ts`
- MQTT shared subscription ต้องทดสอบ routing ของ paho กับ `$share/...` ตั้งแต่ต้น และจำกัด concurrency

## Verification
- แต่ละขั้น: `go vet`, `gofmt -l`, `go test ./...`
- contract test ชุดเดียวกันผ่านทั้ง Nest และ Go
- เทียบ golden response และไฟล์ archive (จำนวนแถวและเนื้อหา)
- ลอง dashboard และ mobile app กับ Go จริงก่อนสลับ
- `EXPLAIN` query หลักของ GORM เทียบกับของเดิม และ load test ingest + SSE

## งานที่พักไว้ (กลับมาทำหลังย้าย)
- เฟส 2 สั่งงานเครื่องทางไกล: ตาราง `device_commands`, `devices/{serial}/command` + `/ack`, ชนิดคำสั่งตายตัว, SUPER/SERVICE, ต้องมี broker ACL รายเครื่องก่อน
- เฟส 3 OTA รายเครื่อง/กลุ่ม: ส่ง checksum, ทยอยปล่อย, อุปกรณ์ rollback ได้
- ค้างของเฟส 1: migration `20261229120000_add_device_diag` ยังไม่ได้รันกับ DB จริง และ firmware ฝั่งอุปกรณ์ยังไม่ส่ง topic ใหม่
- ปิด public download ของ firmware ตอนทำ OTA

## สิ่งที่พบระหว่างทำ

- ค่าใน cache `device:*` ของ Go คนละรูปแบบกับ NestJS ต้องล้าง Redis DB ของ v2 ทั้งตอนสลับไป Go และตอน rollback
- ขั้น 2 เสร็จแล้ว (ดู [go/README.md](../go/README.md))
