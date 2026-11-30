import type { ConfirmChannel } from 'amqplib';
import { SyncMessage } from './build-messages';
import { Publisher } from './relay';

/**
 * publish เข้า topic exchange ด้วย publisher confirm + `mandatory`
 *
 * confirm อย่างเดียวไม่พอ: ถ้ายังไม่มี queue ไหน bind อยู่ broker จะ ack แล้วทิ้ง message เงียบ ๆ
 * `mandatory` ทำให้ได้ `return` กลับมา (มาก่อน ack เสมอ) จึงรู้ว่าห้ามลบแถวออกจาก outbox
 */
export function createAmqpPublisher(channel: ConfirmChannel, exchange: string): Publisher {
  let returned: string[] = [];
  channel.on('return', (msg) => returned.push(msg.fields.routingKey));

  return {
    async publish(messages: SyncMessage[]): Promise<void> {
      returned = [];
      for (const message of messages) {
        // envelope ของ NestJS RMQ transport: { pattern, data }
        channel.publish(exchange, message.pattern, Buffer.from(JSON.stringify(message)), {
          persistent: true,
          mandatory: true,
          contentType: 'application/json',
        });
      }
      await channel.waitForConfirms();
      if (returned.length > 0) {
        throw new Error(
          `unroutable on exchange ${exchange}: ${[...new Set(returned)].join(', ')} ` +
            '(ยังไม่ได้สร้าง/bind legacy_sync_queue?)',
        );
      }
    },
  };
}
