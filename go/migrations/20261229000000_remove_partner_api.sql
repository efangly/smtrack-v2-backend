-- +goose Up
-- +goose StatementBegin
-- ถอด Partner API ออกทั้งระบบ — ข้อมูล key และ request log ถูกลบถาวร
-- ลบตารางลูก (มี FK ไป partner_api_keys) ก่อนตารางแม่
DROP TABLE "partner_api_request_logs";
DROP TABLE "partner_api_key_tenants";
DROP TABLE "partner_api_key_departments_legacy";
DROP TABLE "partner_api_keys";

-- +goose StatementEnd
