# Contract test (black-box)

`test/*.e2e-spec.ts` ยิง server จากภายนอก (HTTP, MQTT, RabbitMQ, CLI) จึงใช้วัดทั้ง NestJS ตัวปัจจุบันและ Go ตัวใหม่
ฝั่ง harness ยังใช้ Prisma seed และตรวจข้อมูลใน DB ตรง ๆ

```bash
npm run test:stack:up     # DB, Redis, RabbitMQ, MQTT, S3 บน 127.0.0.1 (ไม่มี volume)
npm run test:e2e          # build NestJS แล้วรันทั้งชุด
npm run test:stack:down
```

ค่าทั้งหมดมาจาก [test.env](./test.env) ไม่อ่าน `.env` และไม่ยอมรันถ้าปลายทางไม่ใช่เครื่องนี้ เพราะเทสลบข้อมูล
log ของ server อยู่ที่ `server.log`

## วัด server ตัวอื่น

| env | ใช้ทำอะไร |
|---|---|
| `SERVER_CMD` | คำสั่งเปิด server (อ่าน env ชุดเดียวกับ test.env และ `PORT`) |
| `ARCHIVE_JOB_CMD` | คำสั่ง CLI `archive-job` |
| `BASE_URL` | ใช้ server ที่เปิดอยู่แล้ว ไม่เปิดเอง |

```bash
SERVER_CMD="$PWD/go/bin/server" ARCHIVE_JOB_CMD="$PWD/go/bin/archive-job" npx jest --config ./test/jest-e2e.json --ci
```

ใช้ `--ci` เสมอ และ **ห้าม `-u` กับ Go** เพราะ snapshot คือคำตอบอ้างอิงจาก NestJS

## สิ่งที่ server ต้องทำให้เหมือน

- `golden.e2e-spec.ts` ครอบทุก route ใน `routes.json` (status, header และ body ทุก field) พร้อมข้อความ MQTT, `fcm-push` และรูปแบบ SSE
- พฤติกรรมเดิมที่ดูแปลกแต่ถูกบันทึกไว้เป็นสัญญา:
  - `PUT /devices/{id}` ค้นด้วย **serial**
  - `POST /backup/exports/202002` (เดือนผิดรูปแบบ) ตอบ 500
  - ค่าซ้ำตอบ 409 ข้อความ `The value for field 'undefined' already exists`
- ข้อความ CLI `archive-job backfill --dry-run` ต้องมี `backfill log_days YYYY-MM:` ต่อเดือนที่ค้าง
- ชื่อ object ของ archive และลำดับคอลัมน์ใน CSV

## ที่ชุดนี้ไม่ครอบ

- broker ล่มระหว่าง fan-out: คุมด้วย unit test ใน `src/notification/notification.service.spec.ts` ต้องเขียนคู่กันใน Go
- body ของ `GET /health/archive` ตรวจแค่รูปร่าง เพราะ server cache 60 วินาที
- legacy sync (ไม่ port)
