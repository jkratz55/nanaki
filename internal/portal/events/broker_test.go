package events

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBroker_Broadcast_ReachesEverySubscriber(t *testing.T) {
	broker := NewBroker()
	first, second := broker.Subscribe(), broker.Subscribe()
	event := Event{Type: InstanceUpdated, ID: "a"}

	broker.Broadcast(event)
	assert.Equal(t, event, <-first.Events())
	assert.Equal(t, event, <-second.Events())

	first.Close()
	first.Close()
	broker.Broadcast(event)
	_, open := <-first.Events()
	assert.False(t, open)
	assert.Equal(t, event, <-second.Events())
}

func TestBroker_Broadcast_DropsSubscriberThatFallsBehind(t *testing.T) {
	broker := NewBroker()
	slow, quick := broker.Subscribe(), broker.Subscribe()

	for range subscriptionBuffer + 1 {
		broker.Broadcast(Event{Type: InstanceUpdated})
		<-quick.Events()
	}

	received := 0
	for range slow.Events() { // Ends, because the subscription has.
		received++
	}
	assert.Equal(t, subscriptionBuffer, received)
	assert.Len(t, broker.subscriptions, 1)
	slow.Close()
	quick.Close()
}
