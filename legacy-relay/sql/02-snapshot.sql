-- Snapshot ทั้งหมดเข้า outbox ให้ relay ส่งไป v2 — ใช้ตอนเริ่ม sync และใช้ซ่อมข้อมูลซ้ำได้
--
--   psql "$LEGACY_DEVICE_ADMIN_URL" -v ON_ERROR_STOP=1 -f 02-snapshot.sql
--
-- ต้องรันหลัง 01-install.sql และห้ามครอบทั้งไฟล์ด้วย transaction เดียว:
-- relay อ่านทีละ transaction เข้าหน่วยความจำ จึงให้แต่ละตารางเป็นคนละ transaction (autocommit)
-- ลำดับสำคัญ — probe/config/repair/warranty อ้างถึง device ที่ต้องไปถึง v2 ก่อน
-- ระหว่าง snapshot แรกห้ามใช้ฟังก์ชันเปลี่ยนกล่อง (changeDevice)

INSERT INTO legacy_outbox (entity, op, pk, new_row)
SELECT 'device', 'INSERT', d."deviceId", to_jsonb(d) FROM "Devices" d ORDER BY d."seq";

INSERT INTO legacy_outbox (entity, op, pk, new_row)
SELECT 'probe', 'INSERT', p."id", to_jsonb(p) FROM "Probes" p ORDER BY p."createAt", p."id";

INSERT INTO legacy_outbox (entity, op, pk, new_row)
SELECT 'config', 'INSERT', c."id", to_jsonb(c) FROM "Configs" c ORDER BY c."createAt", c."id";

INSERT INTO legacy_outbox (entity, op, pk, new_row)
SELECT 'repair', 'INSERT', r."id", to_jsonb(r) FROM "Repairs" r ORDER BY r."seq";

INSERT INTO legacy_outbox (entity, op, pk, new_row)
SELECT 'warranty', 'INSERT', w."id", to_jsonb(w) FROM "Warranties" w ORDER BY w."createAt", w."id";
