import { createServer, get, IncomingMessage, Server } from 'node:http';
import { AddressInfo } from 'node:net';
import compression from 'compression';
import express from 'express';
import { shouldCompress } from './compression';

describe('compression', () => {
  let server: Server;

  beforeAll((done) => {
    const app = express();
    app.use(compression({ filter: shouldCompress }));
    app.get('/json', (_req, res) => {
      res.json({ data: 'x'.repeat(5000) });
    });
    // แบบเดียวกับ Nest SSE: ตั้ง header ผ่าน writeHead แล้วเขียนค้างไว้ไม่ปิด response
    app.get('/sse', (_req, res) => {
      res.writeHead(200, { 'Content-Type': 'text/event-stream' });
      res.write('data: hello\n\n');
    });
    server = createServer(app).listen(0, done);
  });

  afterAll((done) => {
    server.closeAllConnections();
    server.close(done);
  });

  const request = (path: string): Promise<IncomingMessage> =>
    new Promise((resolve) => {
      const { port } = server.address() as AddressInfo;
      get({ port, path, headers: { 'Accept-Encoding': 'gzip' } }, resolve);
    });

  it('บีบ JSON ขนาดใหญ่', async () => {
    const res = await request('/json');
    expect(res.headers['content-encoding']).toBe('gzip');
    res.destroy();
  });

  it('ไม่บีบ SSE และ event ถึงทันทีโดยไม่ต้องรอปิด response', async () => {
    const res = await request('/sse');
    expect(res.headers['content-encoding']).toBeUndefined();
    const chunk = await new Promise<Buffer>((resolve) => res.once('data', resolve));
    expect(chunk.toString()).toBe('data: hello\n\n');
    res.destroy();
  });
});
