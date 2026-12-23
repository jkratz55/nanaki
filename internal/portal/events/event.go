package events

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jkratz55/nanaki/internal/portal/db"
	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
)

// Type says what kind of thing has changed.
type Type string

// Event types.
const (
	InstanceUpdated      Type = "instance.updated"
	ChangeRequestUpdated Type = "change_request.updated"
	OperationUpdated     Type = "operation.updated"
	ClusterUpdated       Type = "cluster.updated"
	// SessionEnded says that somebody has signed out. The ID is what auth.Caller.Key
	// returns. It ends event streams and is not for clients.
	SessionEnded Type = "session.ended"
	// Resync is never published. The Broker's subscribers receive it when events may
	// have been missed, so that anything could have changed.
	Resync Type = "resync"
)

// Event says that something has changed. The IDs of its team and cluster are there
// for deciding who may know; they are empty if there is none.
type Event struct {
	Type      Type   `json:"type"`
	ID        string `json:"id"`
	TeamID    string `json:"teamId"`
	ClusterID string `json:"clusterId"`
}

// Channel is a PostgreSQL notification channel.
type Channel string

// Channels that every replica listens to.
const (
	ChannelEvents  Channel = "nanaki_events"  // Events, sent by Publish
	ChannelChanges Channel = "nanaki_changes" // there is work for the GitOps worker
	ChannelFleet   Channel = "nanaki_fleet"   // the fleet repository has changed: there is work for the indexer
	ChannelOps     Channel = "nanaki_ops"     // there are operations to send; the payload is the cluster ID
)

var channels = []Channel{ChannelEvents, ChannelChanges, ChannelFleet, ChannelOps}

// Publish announces a change made in tx. The event is sent when tx commits, and not
// at all if it does not.
func Publish(ctx context.Context, tx *db.Tx, event Event) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("publish %s: %w", event.Type, err)
	}
	return Notify(ctx, tx.Queries, ChannelEvents, string(payload))
}

// Notify sends a message to every replica, including this one. If queries belong to a
// transaction, the message is sent when that commits.
func Notify(ctx context.Context, queries *dbgen.Queries, channel Channel, payload string) error {
	err := queries.Notify(ctx, dbgen.NotifyParams{Channel: string(channel), Payload: payload})
	if err != nil {
		return fmt.Errorf("notify %s: %w", channel, err)
	}
	return nil
}
