package sentinel

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jkratz55/nanaki/internal/engine/redisconn"
)

const (
	catchUpPollInterval  = 100 * time.Millisecond
	failoverPollInterval = 250 * time.Millisecond // clients are waiting
)

// FailoverLimits are the time limits of a coordinated failover.
type FailoverLimits struct {
	PauseWrites time.Duration // longest time clients wait; the pause ends by itself
	CatchUp     time.Duration // how long to wait for a replica to have every write
	Failover    time.Duration // how long to wait for the Sentinels to agree on a new master
}

// CoordinatedFailover moves the master role away from oldMaster. Writes wait
// meanwhile, so that no write is accepted that the new master does not have.
//
// Killing the master instead would lose the writes no replica had received yet.
func CoordinatedFailover(ctx context.Context, cluster Cluster, oldMaster Member, limits FailoverLimits) error {
	return coordinatedFailover(ctx, network{}, cluster, oldMaster, limits)
}

func coordinatedFailover(ctx context.Context, connect connector, cluster Cluster, oldMaster Member, limits FailoverLimits) error {
	master, err := connect.openServer(ctx, cluster, oldMaster)
	if err != nil {
		return err
	}
	defer func() { _ = master.Close() }() // Its last command is best effort as well.
	if err := master.PauseWrites(ctx, limits.PauseWrites); err != nil {
		return err
	}
	resume := func() {
		// Clients must not wait longer than necessary, even if ctx has ended. If
		// this fails, the pause runs out.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cluster.Timeout)
		defer cancel()
		_ = master.ResumeWrites(ctx)
	}

	waitForCatchUp(ctx, connect, cluster, oldMaster, master, limits.CatchUp)
	if ctx.Err() != nil {
		resume()
		return ctx.Err()
	}
	if err := startFailover(ctx, connect, cluster, oldMaster); err != nil {
		if ctx.Err() == nil { // Otherwise a Sentinel may have agreed without anybody hearing it.
			resume()
		}
		return err
	}
	// From here on another server may be the master already, and what the old one still accepts
	// is lost. If anything goes wrong, or the Controller stops, the pause therefore runs out by
	// itself. The Sentinels tell the old master some ten seconds after that. In between, it accepts
	// nothing either, because of min-replicas-to-write: its replicas follow the new master.
	newMaster, err := waitForNewMaster(ctx, connect, cluster, oldMaster, limits.Failover)
	if err != nil {
		return err
	}
	if err := master.Follow(ctx, newMaster); err != nil {
		return nil //nolint:nilerr // The failover is complete all the same.
	}
	resume()
	return nil
}

// waitForCatchUp returns when some replica that may become the master has everything the
// master wrote, or after the time limit. Going ahead then is deliberate: with writes paused, at
// most what was in flight is lost.
func waitForCatchUp(
	ctx context.Context, connect connector, cluster Cluster, oldMaster Member, master serverConnection, limit time.Duration,
) {
	replicas := cluster
	replicas.Members = slices.DeleteFunc(others(cluster.Members, oldMaster), func(member Member) bool { return member.Leaving })
	_ = poll(ctx, catchUpPollInterval, limit, func(ctx context.Context) bool {
		written, err := master.Replication(ctx)
		if err != nil {
			return false
		}
		for _, received := range observe(ctx, connect, replicas).Servers {
			if received.Role == redisconn.RoleReplica && received.LinkUp && received.Offset >= written.Offset {
				return true
			}
		}
		return false
	})
}

// startFailover asks the Sentinels one after the other until one agrees. The one
// beside the old master comes last, because its pod is about to go.
func startFailover(ctx context.Context, connect connector, cluster Cluster, oldMaster Member) error {
	var problems []error
	for _, member := range append(others(cluster.Members, oldMaster), oldMaster) {
		connection, err := connect.openSentinel(ctx, cluster, member)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		err = connection.StartFailover(ctx)
		_ = connection.Close() // The reply has been read.
		if err == nil {
			return nil
		}
		problems = append(problems, err)
	}
	return fmt.Errorf("no Sentinel started a failover: %w", errors.Join(problems...))
}

func waitForNewMaster(
	ctx context.Context, connect connector, cluster Cluster, oldMaster Member, limit time.Duration,
) (newMaster Address, err error) {
	err = poll(ctx, failoverPollInterval, limit, func(ctx context.Context) bool {
		votes := map[Address]int{}
		for _, address := range masterAddresses(ctx, connect, cluster) {
			ordinal, known := cluster.Announced[address.Host]
			if !known || ordinal == oldMaster.Ordinal {
				continue
			}
			votes[address]++
			if votes[address] > cluster.Replicas/2 {
				newMaster = address
				return true
			}
		}
		return false
	})
	if err != nil {
		return Address{}, fmt.Errorf("the Sentinels did not agree on a new master within %s: %w", limit, err)
	}
	return newMaster, nil
}

func others(members []Member, excluded Member) []Member {
	var result []Member
	for _, member := range members {
		if member.Ordinal != excluded.Ordinal {
			result = append(result, member)
		}
	}
	return result
}

// poll calls done until it returns true or the limit has passed.
func poll(ctx context.Context, interval, limit time.Duration, done func(context.Context) bool) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if done(ctx) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
