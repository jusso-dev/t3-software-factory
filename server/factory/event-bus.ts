import { EventEmitter } from 'node:events';
import type { FactoryEvent, FactoryJob, UnifiedSchedule } from '../../shared/types.js';

export type StreamPacket =
  | { kind: 'event'; data: FactoryEvent }
  | { kind: 'job'; data: FactoryJob }
  | { kind: 'schedule'; data: UnifiedSchedule }
  | { kind: 'heartbeat'; data: { ts: string } };

export class FactoryEventBus {
  private readonly emitter = new EventEmitter();

  constructor() {
    this.emitter.setMaxListeners(200);
  }

  public emit(packet: StreamPacket): void {
    this.emitter.emit('packet', packet);
  }

  public subscribe(handler: (packet: StreamPacket) => void): () => void {
    this.emitter.on('packet', handler);
    return () => {
      this.emitter.off('packet', handler);
    };
  }
}
