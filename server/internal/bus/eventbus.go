package bus

import (
	"encoding/json"
	"sync"
	"sync/atomic"
)

type FeedEvent struct {
	Seq       int64           `json:"-"`
	ContestID string          `json:"-"`
	Token     string          `json:"token"`
	Type      string          `json:"type"`
	ID        *string         `json:"id"`
	Data      json.RawMessage `json:"data"`
	IsFrozen  bool            `json:"-"`
}

type SystemEvent struct {
	ContestID string      `json:"contest_id"`
	Topic     string      `json:"topic"` // balloon | print | proctor | broadcast | device | screen
	Payload   interface{} `json:"payload"`
}

type EventBus struct {
	mu       sync.RWMutex
	nextID   atomic.Uint64
	feedSubs map[uint64]feedSubscriber
	sysSubs  map[uint64]chan SystemEvent
}

type feedSubscriber struct {
	contestID string
	ch        chan FeedEvent
}

func NewEventBus() *EventBus {
	return &EventBus{
		feedSubs: make(map[uint64]feedSubscriber),
		sysSubs:  make(map[uint64]chan SystemEvent),
	}
}

func (b *EventBus) SubscribeFeed(contestID string, bufSize int) (uint64, <-chan FeedEvent) {
	if bufSize <= 0 {
		bufSize = 512
	}
	id := b.nextID.Add(1)
	ch := make(chan FeedEvent, bufSize)
	b.mu.Lock()
	b.feedSubs[id] = feedSubscriber{contestID: contestID, ch: ch}
	b.mu.Unlock()
	return id, ch
}

func (b *EventBus) UnsubscribeFeed(id uint64) {
	b.mu.Lock()
	if sub, ok := b.feedSubs[id]; ok {
		delete(b.feedSubs, id)
		close(sub.ch)
	}
	b.mu.Unlock()
}

func (b *EventBus) PublishFeed(ev FeedEvent) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, sub := range b.feedSubs {
		if sub.contestID != "" && sub.contestID != ev.ContestID {
			continue
		}
		select {
		case sub.ch <- ev:
		default:
			// Slow subscriber will catch up via DB cursor on next cycle
		}
	}
}

func (b *EventBus) SubscribeSystem(bufSize int) (uint64, <-chan SystemEvent) {
	if bufSize <= 0 {
		bufSize = 256
	}
	id := b.nextID.Add(1)
	ch := make(chan SystemEvent, bufSize)
	b.mu.Lock()
	b.sysSubs[id] = ch
	b.mu.Unlock()
	return id, ch
}

func (b *EventBus) UnsubscribeSystem(id uint64) {
	b.mu.Lock()
	if ch, ok := b.sysSubs[id]; ok {
		delete(b.sysSubs, id)
		close(ch)
	}
	b.mu.Unlock()
}

func (b *EventBus) PublishSystem(ev SystemEvent) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, ch := range b.sysSubs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (b *EventBus) ActiveFeedSubscribers() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.feedSubs)
}
