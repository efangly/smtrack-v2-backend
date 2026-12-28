import { INestApplication } from '@nestjs/common';
import compression from 'compression';
import { Request, Response } from 'express';

/**
 * บีบอัด response (ลดเวลาโหลดของ mobile) — ยกเว้น SSE เพราะ compression จะ buffer
 * จน event ไม่ถึง client ทันที
 */
export function shouldCompress(req: Request, res: Response): boolean {
  if (String(res.getHeader('Content-Type') ?? '').startsWith('text/event-stream')) return false;
  return compression.filter(req, res);
}

export function useCompression(app: INestApplication): void {
  app.use(compression({ filter: shouldCompress }));
}
