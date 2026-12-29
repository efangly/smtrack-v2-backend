import { flushCache } from './utils/harness';

// server ตัวเดียวใช้ร่วมกันทุกไฟล์ — ล้าง cache ที่ค้างจากข้อมูล seed ของไฟล์ก่อนหน้า
beforeAll(flushCache);
