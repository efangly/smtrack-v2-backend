# SMtrack backend (Go)

การเขียนใหม่ของ backend ตาม [แผน](../docs/go-migration-plan.md) และ [ADR-0009](../docs/adr/0009-rewrite-backend-in-go-before-cutover.md) ยังไม่ deploy

| ขั้น | สถานะ |
|---|---|
| 1 โครง | config, log, envelope/error, JWT + scope, health, OTel, goose, GORM model |
| 2 จัดการอุปกรณ์ | device (swap, assignment, audit), probe, config, adjust, repair, warranty, firmware, user audit |
| 3 ingest / real-time | ยังไม่เริ่ม |
| 4 รายงาน / archive | ยังไม่เริ่ม |

## คำสั่ง

```bash
go run ./cmd/migrate    # ลง schema (อ่าน DATABASE_URL)
go run ./cmd/server
go test ./...           # เทสที่ใช้ DB จะ skip ถ้าไม่ตั้ง TEST_DATABASE_URL (ต้องเป็น DB ทิ้งได้ เปิด TimescaleDB)
```

## โครง

`internal/core` (domain, ports, services) ไม่ import framework หรือ driver ใด ๆ และ domain ไม่มี struct tag (`internal/arch_test.go` บังคับ)
ของภายนอกอยู่ใน `internal/adapters`

## กติกาที่ต้องรู้

- ตารางทั้งหมดเข้าถึงผ่าน `ports.Store[E]` ตัวเดียว เงื่อนไขอ้างด้วยชื่อ field ของ entity
- entity กับ row ของ GORM มี field ตรงกันทุกตัว จึงแปลงชนิดกันได้ตรง ๆ เพิ่มคอลัมน์ต้องเพิ่มทั้งคู่
- JSON ของ API สร้างจาก entity โดย `internal/adapters/wire` (ชื่อ field ขึ้นต้นตัวเล็ก) จึงต้องตั้งชื่อแบบ `DeviceId` ไม่ใช่ `DeviceID`
- **ห้าม GORM AutoMigrate** schema เปลี่ยนผ่านไฟล์ใน `migrations/` เท่านั้น และก่อน cutover ต้องมีคู่ใน `prisma/migrations` (เทสบังคับ)
- `cmd/migrate` รับช่วง DB ที่ Prisma ลงไว้: ไฟล์ที่ Prisma ทำเสร็จแล้วถือว่าลงแล้ว ที่เหลือจึงรัน
- model ไม่มี tag `default` เพราะ GORM จะข้าม `false`/`0` ค่าเริ่มต้นที่ระบบพึ่งต้องตั้งในโค้ดตอนสร้างแถว
- เวลาใน DB เป็น `timestamp` เก็บ UTC: connection แปลงให้ทุกค่าที่เขียน ส่วน JSON ใช้ `pkg/jsontime`
- ข้อความและรูปแบบ error ต้องเหมือน NestJS: ใช้ `domain.Error` และ `database.TranslateError`

## วัดเทียบกับ NestJS

```bash
go build -o bin/server ./cmd/server
cd .. && npm run test:stack:up
SERVER_CMD="$PWD/go/bin/server" npx jest --config ./test/jest-e2e.json --ci \
  app.e2e adjust device.e2e probe device-config device-repair warranties firmware user-audit
```

ดู [test/blackbox/README.md](../test/blackbox/README.md)

`device-swap` ยังใช้ `/logday` และ `/graph` (ขั้น 3-4)

## ที่ต่างจาก NestJS โดยตั้งใจ

- สลับกล่องแล้วล้าง cache ของ `GET /devices` ด้วย (ของเดิมตอบค่าเก่าได้นานถึง 5 นาที)
- audit เขียนเสร็จก่อนตอบ request
- ชื่อไฟล์ภาษาไทยใน multipart เก็บเป็น UTF-8 (ของเดิมเพี้ยนเป็น latin1)
