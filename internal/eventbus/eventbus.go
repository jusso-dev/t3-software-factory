package eventbus

import (
	"sync"

	"github.com/jusso-dev/t3-software-factory/internal/types"
)

// PacketKind matches StreamPacket['kind'] in server/factory/event-bus.ts and SSE event names.
type PacketKind string

const (
	KindEvent     PacketKind = "event"
	KindJob       PacketKind = "job"
	KindSchedule  PacketKind = "schedule"
	KindHeartbeat PacketKind = "heartbeat"
)

// HeartbeatData matches `{ ts: string }` in server/factory/event-bus.ts.
type HeartbeatData struct {
	TS string `json:"ts"`
}

// StreamPacket represents a fan-out event sent over `/api/events/stream` SSE.
type StreamPacket struct {
	Kind PacketKind `json:"kind"`
	Data any        `json:"data"`
}

// NewEventPacket creates a StreamPacket for a FactoryEvent.
func NewEventPacket(ev types.FactoryEvent) StreamPacket {
	return StreamPacket{Kind: KindEvent, Data: ev}
}

// NewJobPacket creates a StreamPacket for a FactoryJob.
func NewJobPacket(job types.FactoryJob) StreamPacket {
	return StreamPacket{Kind: KindJob, Data: job}
}

// NewSchedulePacket creates a StreamPacket for a UnifiedSchedule.
func NewSchedulePacket(sched types.UnifiedSchedule) StreamPacket {
	return StreamPacket{Kind: KindSchedule, Data: sched}
}

// NewHeartbeatPacket creates a StreamPacket for an SSE heartbeat.
func NewHeartbeatPacket(ts string) StreamPacket {
	return StreamPacket{Kind: KindHeartbeat, Data: HeartbeatData{TS: ts}}
}

// Bus is a goroutine-safe in-process pub/sub fan-out bus matching server/factory/event-bus.ts.
type Bus struct {
	mu      sync.RWMutex
	nextID  uint64
	subs    map[uint64]chan StreamPacket
	bufSize int
	closed  bool
}

const defaultBufferSize = 64

// New creates a new Bus with the default per-subscriber channel buffer (64).
func New() *Bus {
	return NewWithBuffer(defaultBufferSize)
}

// NewWithBuffer creates a new Bus with a custom per-subscriber channel buffer size.
func NewWithBuffer(bufSize int) *Bus {
	if bufSize <= 0 {
		bufSize = defaultBufferSize
	}
	return &Bus{
		subs:    make(map[uint64]chan StreamPacket),
		bufSize: bufSize,
	}
}

// Emit broadcasts packet to all current subscribers without blocking on slow consumers.
func (b *Bus) Emit(packet StreamPacket) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.closed {
		return
	}
	for _, ch := range b.subs {
		select {
		case ch <- packet:
		default:
			// Slow SSE client; drop packet rather than stalling the factory engine.
		}
	}
}

// Subscribe registers a new subscriber and returns its packet channel and an idempotent unsubscribe func.
func (b *Bus) Subscribe() (<-chan StreamPacket, func()) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		ch := make(chan StreamPacket)
		close(ch)
		return ch, func() {}
	}
	b.nextID++
	id := b.nextID
	ch := make(chan StreamPacket, b.bufSize)
	b.subs[id] = ch
	b.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			b.mu.Lock()
			if existing, ok := b.subs[id]; ok {
				delete(b.subs, id)
				close(existing)
			}
			b.mu.Unlock()
		})
	}
	return ch, unsubscribe
}

// SubscribeFunc registers a callback handler (parity with TS `bus.subscribe(handler)`).
// Returns an idempotent unsubscribe func that waits for the dispatch goroutine to finish.
func (b *Bus) SubscribeFunc(handler func(StreamPacket)) func() {
	ch, unsub := b.Subscribe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for pkt := range ch {
			handler(pkt)
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			unsub()
			<-done
		})
	}
}

// SubscriberCount returns the number of active subscribers.
func (b *Bus) SubscriberCount() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subs)
}

// Close closes the bus and all active subscriber channels. Idempotent.
func (b *Bus) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	for id, ch := range b.subs {
		delete(b.subs, id)
		close(ch)
	}
}
