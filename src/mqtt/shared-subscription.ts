/**
 * ครอบ topic ด้วย shared subscription (MQTT 5 / mosquitto ≥2): broker ส่งแต่ละ message ให้
 * replica เดียวในกลุ่ม (Nest ตัด `$share/<group>/` ออกตอน match)
 * ตั้ง MQTT_SHARED_GROUP=none เพื่อปิด เช่นกับ broker ที่ไม่รองรับ
 *
 * อ่าน process.env ตรง ๆ เพราะ decorator ถูก evaluate ก่อน Nest DI พร้อม
 */
export function sharedSubscription(topic: string, groupSuffix = ''): string {
  const group = process.env.MQTT_SHARED_GROUP || 'smtrack-ingest';
  return group === 'none' ? topic : `$share/${group}${groupSuffix}/${topic}`;
}
