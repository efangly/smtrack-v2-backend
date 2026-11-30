-- Legacy sync outbox (ADR-0008) — รันบน DB ของ smtrack-device-service เท่านั้น
--
--   psql "$LEGACY_DEVICE_ADMIN_URL" -v ON_ERROR_STOP=1 -f 01-install.sql
--
-- ⚠️ trigger อยู่ใน transaction ของระบบเดิม: ถ้า trigger พัง การเขียนของ production จะพังด้วย
--    ต้องซ้อมบนสำเนา DB ก่อน และเตรียม 99-uninstall.sql ไว้ถอนทันที
-- ⚠️ outbox มี Wi-Fi password และ device token — ห้ามให้สิทธิ์อ่านกับ user อื่นนอกจาก relay
-- ⚠️ ตารางนี้อยู่นอก Prisma schema ของระบบเดิม: `prisma db push` / `migrate reset` จะลบทิ้ง

BEGIN;

CREATE TABLE legacy_outbox (
  id          bigserial   PRIMARY KEY,
  -- relay ส่งทีละ transaction ครบทุกแถว จึงต้องรู้ว่าแถวไหนเกิดพร้อมกัน
  txid        bigint      NOT NULL DEFAULT txid_current(),
  entity      text        NOT NULL,
  op          text        NOT NULL,
  pk          text        NOT NULL,
  old_row     jsonb,
  new_row     jsonb,
  -- ตัวตัดสิน last-writer-wins ฝั่ง v2 (แทน updateAt ของระบบเดิมที่ปน timezone สองแบบ)
  occurred_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX legacy_outbox_txid_idx ON legacy_outbox (txid);

REVOKE ALL ON legacy_outbox FROM PUBLIC;

-- SECURITY DEFINER: user ของแอปเดิมเขียน outbox ได้ผ่าน trigger โดยไม่ต้องมีสิทธิ์บนตาราง
CREATE FUNCTION legacy_outbox_capture() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
  entity_name text := TG_ARGV[0];
  pk_column   text := TG_ARGV[1];
  old_json    jsonb;
  new_json    jsonb;
  -- `online` มีเส้นทาง device-online/offline อยู่แล้ว ส่วนชื่อ hospital/ward v2 ไม่เก็บ
  ignored     text[] := ARRAY['online', 'updateAt', 'hospitalName', 'wardName'];
BEGIN
  IF TG_OP <> 'INSERT' THEN old_json := to_jsonb(OLD); END IF;
  IF TG_OP <> 'DELETE' THEN new_json := to_jsonb(NEW); END IF;

  IF entity_name = 'device' AND TG_OP = 'UPDATE'
     AND (old_json - ignored) = (new_json - ignored) THEN
    RETURN NULL;
  END IF;

  INSERT INTO public.legacy_outbox (entity, op, pk, old_row, new_row)
  VALUES (entity_name, TG_OP, COALESCE(new_json, old_json) ->> pk_column, old_json, new_json);

  RETURN NULL;
END;
$$;

CREATE TRIGGER legacy_outbox_devices
  AFTER INSERT OR UPDATE OR DELETE ON "Devices"
  FOR EACH ROW EXECUTE FUNCTION legacy_outbox_capture('device', 'deviceId');

CREATE TRIGGER legacy_outbox_probes
  AFTER INSERT OR UPDATE OR DELETE ON "Probes"
  FOR EACH ROW EXECUTE FUNCTION legacy_outbox_capture('probe', 'id');

CREATE TRIGGER legacy_outbox_configs
  AFTER INSERT OR UPDATE OR DELETE ON "Configs"
  FOR EACH ROW EXECUTE FUNCTION legacy_outbox_capture('config', 'id');

CREATE TRIGGER legacy_outbox_repairs
  AFTER INSERT OR UPDATE OR DELETE ON "Repairs"
  FOR EACH ROW EXECUTE FUNCTION legacy_outbox_capture('repair', 'id');

CREATE TRIGGER legacy_outbox_warranties
  AFTER INSERT OR UPDATE OR DELETE ON "Warranties"
  FOR EACH ROW EXECUTE FUNCTION legacy_outbox_capture('warranty', 'id');

COMMIT;

-- user ของ relay (ตั้งรหัสผ่านเองนอกไฟล์นี้) — เข้าได้เฉพาะ outbox:
--   CREATE ROLE legacy_relay LOGIN PASSWORD '...';
--   GRANT USAGE ON SCHEMA public TO legacy_relay;
--   GRANT SELECT, DELETE ON legacy_outbox TO legacy_relay;
