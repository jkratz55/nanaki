package events

import "sync"

// subscriptionBuffer is how many events a subscriber can be behind.
const subscriptionBuffer = 64

// Broker hands events to the subscribers in this process. It is safe for concurrent
// use.
type Broker struct {
	mu            sync.Mutex
	subscriptions map[*Subscription]struct{}
}

// Subscription receives events from a Broker.
type Subscription struct {
	broker *Broker
	events chan Event
}

// NewBroker returns a Broker without subscribers.
func NewBroker() *Broker {
	return &Broker{subscriptions: make(map[*Subscription]struct{})}
}

// Subscribe starts a subscription, which the caller must close.
func (b *Broker) Subscribe() *Subscription {
	subscription := &Subscription{broker: b, events: make(chan Event, subscriptionBuffer)}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.subscriptions[subscription] = struct{}{}
	return subscription
}

// Broadcast hands event to every subscriber. It never waits: a subscriber whose
// buffer is full is dropped, and has to start afresh.
func (b *Broker) Broadcast(event Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for subscription := range b.subscriptions {
		select {
		case subscription.events <- event:
		default:
			b.remove(subscription)
		}
	}
}

// remove ends a subscription. The caller holds the lock.
func (b *Broker) remove(subscription *Subscription) {
	if _, found := b.subscriptions[subscription]; found {
		delete(b.subscriptions, subscription)
		close(subscription.events)
	}
}

// Events returns the channel of events. It is closed when the subscription ends,
// either through Close or because the subscriber was too slow.
func (s *Subscription) Events() <-chan Event {
	return s.events
}

// Close ends the subscription. It may be called more than once.
func (s *Subscription) Close() {
	s.broker.mu.Lock()
	defer s.broker.mu.Unlock()
	s.broker.remove(s)
}
