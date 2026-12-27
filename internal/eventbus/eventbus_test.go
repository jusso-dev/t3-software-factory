package eventbus

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jusso-dev/t3-software-factory/internal/types"
)

func TestBusFanOutAndUnsubscribe(t *testing.T) {
	bus := New()
	defer bus.Close()

	ch1, unsub1 := bus.Subscribe()
	ch2, unsub2 := bus.Subscribe()
	if bus.SubscriberCount() != 2 {
		t.Fatalf("expected 2 subscribers, got %d", bus.SubscriberCount())
	}

	ev := types.FactoryEvent{
		ID:        1,
		Type:      "job.queued",
		Severity:  types.EventSeverityInfo,
		Title:     "Queued test",
		CreatedAt: types.NowISO(),
	}
	bus.Emit(NewEventPacket(ev))

	for i, ch := range []<-chan StreamPacket{ch1, ch2} {
		select {
		case pkt := <-ch:
			if pkt.Kind != KindEvent {
				t.Fatalf("sub %d: expected kind %q, got %q", i, KindEvent, pkt.Kind)
			}
		case <-time.After(time.Second):
			t.Fatalf("sub %d: timed out waiting for packet", i)
		}
	}

	// Unsubscribe is idempotent
	unsub1()
	unsub1()
	if bus.SubscriberCount() != 1 {
		t.Fatalf("expected 1 subscriber after unsub1, got %d", bus.SubscriberCount())
	}
	if _, open := <-ch1; open {
		t.Fatalf("expected ch1 closed")
	}

	bus.Emit(NewHeartbeatPacket(types.NowISO()))
	select {
	case pkt := <-ch2:
		if pkt.Kind != KindHeartbeat {
			t.Fatalf("expected heartbeat, got %q", pkt.Kind)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for heartbeat on ch2")
	}

	unsub2()
	if bus.SubscriberCount() != 0 {
		t.Fatalf("expected 0 subscribers, got %d", bus.SubscriberCount())
	}
}

func TestBusSubscribeFuncAndConcurrency(t *testing.T) {
	bus := NewWithBuffer(16)
	var received atomic.Int64

	unsub := bus.SubscribeFunc(func(pkt StreamPacket) {
		if pkt.Kind == KindJob {
			received.Add(1)
		}
	})

	// Slow consumer that never reads should not block Emit
	_, unsubSlow := bus.Subscribe()
	defer unsubSlow()

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				bus.Emit(NewJobPacket(types.FactoryJob{ID: "job_1", Status: types.JobStatusRunning}))
			}
		}()
	}
	wg.Wait()
	unsub()

	if received.Load() == 0 {
		t.Fatalf("expected SubscribeFunc to receive packets")
	}

	bus.Close()
	// Emit and Subscribe after Close are safe no-ops
	bus.Emit(NewHeartbeatPacket(types.NowISO()))
	ch, cleanup := bus.Subscribe()
	defer cleanup()
	if _, open := <-ch; open {
		t.Fatalf("expected closed channel when subscribing to closed bus")
	}
}
