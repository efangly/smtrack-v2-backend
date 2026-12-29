-- +goose Up
-- +goose StatementBegin
-- กันแจ้งเตือนซ้ำช่วง legacy sync: redeliver, replay จาก DLQ และ backfill ที่ทับกับของ live
--
-- เขียนมือด้วยเหตุผลเดียวกับ 20261108000000_log_days_idempotent_ingest
-- unique index ของ hypertable ต้องมี partition column (create_at) อยู่ใน key
-- แถวที่ source_id เป็น NULL (สร้างใน v2 เอง) ไม่ถูกบังคับ unique

ALTER TABLE "notifications" ADD COLUMN "source_id" TEXT;

CREATE UNIQUE INDEX "notifications_source_id_create_at_key"
  ON "notifications" ("source_id", "create_at");

-- +goose StatementEnd
