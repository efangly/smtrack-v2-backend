-- +goose Up
-- +goose StatementBegin
-- error/เหตุการณ์ และสถานะสุขภาพของอุปกรณ์ (สำหรับทีม service)
--
-- เขียนมือเหมือน device_audit migration เพราะต้องต่อท้ายด้วย TimescaleDB DDL
-- (create_hypertable / add_retention_policy) ที่ prisma migrate diff มองไม่เห็น

CREATE TABLE "device_events" (
    "id" TEXT NOT NULL,
    "serial" TEXT NOT NULL,
    "occurred_at" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "severity" TEXT NOT NULL,
    "code" TEXT NOT NULL,
    "message" TEXT,
    "context" JSONB,
    "firmware" TEXT,
    "count" INTEGER NOT NULL DEFAULT 1,
    "create_at" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,

    -- unique/PK ของ hypertable ต้องมี partition column อยู่ใน key
    CONSTRAINT "device_events_pkey" PRIMARY KEY ("id", "occurred_at")
);

CREATE TABLE "device_health" (
    "serial" TEXT NOT NULL,
    "reported_at" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "rssi" INTEGER,
    "free_heap" INTEGER,
    "uptime" INTEGER,
    "battery" INTEGER,
    "firmware" TEXT,
    "create_at" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,

    CONSTRAINT "device_health_pkey" PRIMARY KEY ("serial", "reported_at")
);

CREATE UNIQUE INDEX "device_events_serial_code_occurred_at_key"
  ON "device_events" ("serial", "code", "occurred_at");
CREATE INDEX "device_events_serial_occurred_at_idx" ON "device_events" ("serial", "occurred_at");
CREATE INDEX "device_events_severity_occurred_at_idx" ON "device_events" ("severity", "occurred_at");

ALTER TABLE "device_events" ADD CONSTRAINT "device_events_serial_fkey"
  FOREIGN KEY ("serial") REFERENCES "hardware" ("serial") ON DELETE CASCADE ON UPDATE CASCADE;
ALTER TABLE "device_health" ADD CONSTRAINT "device_health_serial_fkey"
  FOREIGN KEY ("serial") REFERENCES "hardware" ("serial") ON DELETE CASCADE ON UPDATE CASCADE;

SELECT create_hypertable('"device_events"', 'occurred_at');
SELECT create_hypertable('"device_health"', 'reported_at');

SELECT add_retention_policy('"device_events"', INTERVAL '1 year');
SELECT add_retention_policy('"device_health"', INTERVAL '90 days');

-- +goose StatementEnd
