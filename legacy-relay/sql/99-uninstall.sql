-- ถอน outbox และ trigger ทั้งหมดออกจาก DB ของ smtrack-device-service (ตอน cutover หรือเมื่อ trigger มีปัญหา)
--
--   psql "$LEGACY_DEVICE_ADMIN_URL" -v ON_ERROR_STOP=1 -f 99-uninstall.sql
--
-- ⚠️ แถวที่ยังค้างใน outbox จะหายไป ถ้ายังจะ sync ต่อ ต้องติดตั้งใหม่แล้วรัน 02-snapshot.sql
--    ซึ่ง "ไม่ครอบคลุมการลบ" ที่เกิดระหว่างนั้น ต้องใช้ reconciliation ตรวจ

BEGIN;
DROP TRIGGER IF EXISTS legacy_outbox_devices ON "Devices";
DROP TRIGGER IF EXISTS legacy_outbox_probes ON "Probes";
DROP TRIGGER IF EXISTS legacy_outbox_configs ON "Configs";
DROP TRIGGER IF EXISTS legacy_outbox_repairs ON "Repairs";
DROP TRIGGER IF EXISTS legacy_outbox_warranties ON "Warranties";
DROP FUNCTION IF EXISTS legacy_outbox_capture();
DROP TABLE IF EXISTS legacy_outbox;
COMMIT;
