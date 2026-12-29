# สลับจาก NestJS ไป Go (ขั้น 5 ของ [go-migration-plan](./go-migration-plan.md))

หลังสลับ: Go รับ API, SSE, MQTT, `log_queue`, `device_online_queue` และงาน archive
NestJS เหลือ `APP_ROLE=legacy-worker` (อ่าน `legacy_sync_queue` อย่างเดียว), `legacy-relay` และ `legacy-reconcile`
schema และ migrate Job (Prisma) **ไม่เปลี่ยน** จนกว่าจะ cutover จึงถอยกลับได้

## ลำดับ

ทำทีละขั้น ตรวจผ่านแล้วจึงไปต่อ

1. merge PR แก้ archive เข้า `main`
2. merge `feat/go-migration` เข้า `main` ⚠️ **ขั้นนี้ deploy NestJS รุ่นใหม่ด้วย** ซึ่งมีของที่ยังไม่เคยขึ้นจริง:
   - migration `20261229120000_add_device_diag` (migrate Job รันให้)
   - สิทธิ์แก้ firmware เข้มขึ้น, ตรวจ checksum และ API/MQTT ของ device-diag
3. ตรวจ: CI เขียวทุก job, มี image `smtrack-backend-go`, และ `smtrack-v2/kustomization.yaml` ใน gitops
   มีรายการ `smtrack-backend-go` (CI เป็นคนเพิ่ม **ถ้ายังไม่มี ห้ามทำขั้นถัดไป**) และระบบยังทำงานปกติ
4. merge branch `smtrack-v2-go-switch` ของ repo gitops ⚠️ **นี่คือการสลับ** (Argo sync อัตโนมัติ)
5. ล้าง cache ของ v2: `redis-cli -u "$REDIS_URL" FLUSHDB`
   ⚠️ ตรวจก่อนว่า DB index ใน `REDIS_URL` เป็นของ v2 ตัวเดียว ไม่มีระบบอื่นใช้
6. ตรวจ (ตารางด้านล่าง)
7. reconcile ผ่าน 3 วันติดตามเกณฑ์เดิม แล้วจึง cutover

## ตรวจหลังสลับ

| ตรวจ | ต้องได้ |
|---|---|
| `curl -fsS https://<host>/log/health` | `status: ok` |
| RabbitMQ → Queues | `log_queue`, `device_online_queue`, `legacy_sync_queue` มี consumer อย่างละ 1 |
| `kubectl -n smtrack logs deploy/smtrack-v2-backend` | `MQTT subscribed` สามบรรทัด ไม่มี `ERROR` ต่อเนื่อง |
| `kubectl -n smtrack logs deploy/smtrack-v2-legacy-worker` | `role legacy-worker, consumers: legacy-sync` |
| log ใหม่ของอุปกรณ์ | เข้าต่อเนื่อง เวลาตรงกับเวลาจริง |
| dashboard และ mobile app | login, รายการอุปกรณ์, กราฟ, แจ้งเตือน, ค่าใหม่เด้งเอง |
| push notification | เข้ามือถือ (`fcm_notification_queue` ไม่ค้าง) |
| แก้ชื่ออุปกรณ์ทดสอบในระบบเดิม | เปลี่ยนใน v2 ภายในไม่กี่วินาที |
| `curl https://<host>/log/health/archive` | 200 |

ค่าที่ sync เข้าทาง worker ไม่ส่ง SSE ไปหา dashboard (SSE อยู่ในโปรเซสของ Go) ต้อง refresh

## ถอยกลับ (ก่อน cutover)

revert commit ของ gitops ที่ merge ในขั้น 4 แล้ว push Argo จะกลับไปใช้ NestJS และลบ `legacy-worker` (`prune: true`)
จากนั้นล้าง cache แบบขั้น 5 ข้อมูลไม่ต้องย้าย เพราะใช้ DB และ schema เดียวกัน

## ผลที่ทดสอบในเครื่อง

- contract test ชุดเดียวกันผ่านกับทั้ง NestJS และ Go
- `test/load/ingest.js`: burst ทาง MQTT และ RabbitMQ, restart broker ทั้งสองแล้วต่อกลับได้
  Go เก็บได้ราว 1,500 ข้อความ/วินาทีทาง MQTT และ 500 ทาง RabbitMQ (NestJS ราว 350 และ 300)
- `test/load/pair.js`: Go คู่กับ legacy worker แบ่งคิวถูกต้อง และเห็นข้อมูลที่ sync ทันที
- image ของ Go รันแบบ filesystem อ่านอย่างเดียวด้วย uid 10001 ได้

**ยังไม่ได้ทดสอบ:** dashboard และ mobile app กับ Go, broker และ DB จริง, SSE ที่มีผู้ใช้จำนวนมาก, image ที่ CI build
