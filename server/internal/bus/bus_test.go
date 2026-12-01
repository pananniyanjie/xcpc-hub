package bus

import (
	"sync"
	"testing"
	"time"
)

func TestEventBusSlowConsumerAndContestIsolation(t *testing.T) {
	b := NewEventBus()

	// Contest A: one fast consumer, one intentionally slow (unbuffered/tiny) consumer
	fastID, fastCh := b.SubscribeFeed("contest_a", 64)
	slowID, _ := b.SubscribeFeed("contest_a", 1)
	defer b.UnsubscribeFeed(fastID)
	defer b.UnsubscribeFeed(slowID)

	// Contest B: completely isolated consumer
	otherID, otherCh := b.SubscribeFeed("contest_b", 64)
	defer b.UnsubscribeFeed(otherID)

	if got := b.ActiveFeedSubscribers(); got != 3 {
		t.Fatalf("expected 3 subscribers, got %d", got)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			b.PublishFeed(FeedEvent{
				ContestID: "contest_a",
				Type:      "submissions",
				Token:     "tok",
			})
		}
	}()

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("PublishFeed blocked on slow consumer!")
	}

	// Fast consumer on contest_a receives all 20 events
	receivedA := 0
	for len(fastCh) > 0 {
		<-fastCh
		receivedA++
	}
	if receivedA != 20 {
		t.Fatalf("expected fast consumer to receive 20 events, got %d", receivedA)
	}

	// Contest B consumer must receive 0 events from contest_a
	if len(otherCh) != 0 {
		t.Fatalf("expected 0 cross-contest events on contest_b, got %d", len(otherCh))
	}
}
