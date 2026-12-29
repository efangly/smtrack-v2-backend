/**
 * บทบาทของ process ช่วงสลับไป Go (docs/go-switch-runbook.md)
 *
 * - `all` (default): ทำทุกอย่างเหมือนเดิม
 * - `legacy-worker`: consume เฉพาะ legacy sync — MQTT และ queue อื่นเป็นของ service Go แล้ว
 *   ถ้า consume ซ้ำ ข้อความจะถูกแบ่งกันระหว่างสอง service
 */
export type AppRole = 'all' | 'legacy-worker';

export type Consumer = 'mqtt' | 'events' | 'logs' | 'legacy-sync';

export function parseAppRole(value: string | undefined): AppRole {
  if (!value || value === 'all') return 'all';
  if (value === 'legacy-worker') return value;
  // สะกดผิดแล้วปล่อยเป็น all จะกลายเป็นแย่งข้อความกับ service Go เงียบ ๆ
  throw new Error(`APP_ROLE ไม่รู้จัก: "${value}" (all | legacy-worker)`);
}

export function consumersFor(role: AppRole, legacySyncEnabled: boolean): Consumer[] {
  if (role === 'legacy-worker') return ['legacy-sync'];
  return ['mqtt', 'events', 'logs', ...(legacySyncEnabled ? (['legacy-sync'] as const) : [])];
}
