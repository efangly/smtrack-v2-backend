# Device diagnostics — สัญญา MQTT สำหรับฝั่ง firmware

ข้อมูลนี้ใช้โดยทีม service (SUPER/SERVICE) เท่านั้น ส่วน telemetry ยังส่งที่ `devices/{serial}/log` เหมือนเดิม

- serial อ่านจาก **topic** เท่านั้น ค่า `serial` ใน payload ถูกทิ้ง
- กล่องต้องมีอยู่ในระบบแล้ว (`hardware`) ไม่งั้น message ถูกปฏิเสธ
- QoS 1, ไม่ใช้ retain, payload เป็น JSON
- เวลา (`occurredAt`, `reportedAt`) เป็นเวลาไทย ตีความแบบเดียวกับ `sendTime` ของ telemetry (timezone suffix ถูกตัดทิ้ง)
  ถ้าเก่ากว่าปี 2020 หรือล้ำอนาคตเกิน 1 วัน ระบบใช้เวลา server แทน
- ควรส่งเวลามาเสมอ: ระบบใช้เวลากันแถวซ้ำเมื่อ broker ส่งซ้ำ ถ้าไม่ส่งจะกันไม่ได้

## `devices/{serial}/event`

```json
{
  "severity": "error",
  "code": "SENSOR_READ_FAIL",
  "message": "SHT-31 timeout",
  "context": { "probe": "1" },
  "firmware": "2.0.0",
  "count": 12,
  "occurredAt": "2026-12-29T14:30:00"
}
```

| field | บังคับ | ข้อจำกัด |
|---|---|---|
| `severity` | ใช่ | `info` `warning` `error` `critical` |
| `code` | ใช่ | ≤64 ตัวอักษร |
| `message` | ไม่ | ≤500 ตัวอักษร |
| `context` | ไม่ | object ≤4096 bytes |
| `firmware` | ไม่ | ≤32 ตัวอักษร |
| `count` | ไม่ | 1–1,000,000 |
| `occurredAt` | ไม่ | |

แถวซ้ำตัดสินจาก `serial` + `code` + `occurredAt`

**จำกัดอัตราที่ฝั่งอุปกรณ์:** error เดิมที่เกิดรัว ๆ ให้รวมเป็น message เดียวพร้อม `count` (เช่น ไม่เกินนาทีละครั้งต่อ `code`) backend ไม่ได้จำกัดให้

## `devices/{serial}/health`

ส่งตามรอบ (เสนอทุก 5 นาที) ทุก field ไม่บังคับ

```json
{ "rssi": -61, "freeHeap": 182344, "uptime": 86400, "battery": 87, "firmware": "2.0.0", "reportedAt": "2026-12-29T14:30:00" }
```

`rssi` -200–0 (dBm), `uptime` เป็นวินาที, `battery` 0–100 ค่า `firmware` จากรายงานล่าสุดจะอัปเดตเวอร์ชันของกล่องในระบบ

## เก็บนานเท่าไร

event 1 ปี, health 90 วัน แล้วลบอัตโนมัติ (ไม่เข้า archive)

## ยังต้องทำที่ broker

ตั้ง ACL ให้อุปกรณ์ publish ได้เฉพาะ `devices/{serial ของตัวเอง}/#` ไม่งั้นกล่องหนึ่งส่งข้อมูลในชื่อกล่องอื่นได้
