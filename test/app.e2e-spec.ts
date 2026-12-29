import request from 'supertest';
import { API_PREFIX, BASE_URL } from './utils/harness';

describe('Server (contract) — smoke', () => {
  // health ไม่ถูกห่อด้วย envelope — body คือผลตรวจตรง ๆ
  it('GET /health ตอบ 200 และรายงานว่า database ต่อได้', async () => {
    const res = await request(BASE_URL).get(`${API_PREFIX}/health`);

    expect(res.status).toBe(200);
    expect(res.body.status).toBe('ok');
  });
});
