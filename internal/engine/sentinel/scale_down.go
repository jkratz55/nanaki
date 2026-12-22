package sentinel

import (
	"context"
	"errors"
)

// PreventPromotion makes sure that none of the members becomes the master, since
// their pods are about to be removed. It returns whether every Sentinel knows,
// which takes a few seconds after the first call. A failover started before that
// may still choose one of them.
//
// Servers that do not answer are left out. A Sentinel would not choose them.
func PreventPromotion(ctx context.Context, cluster Cluster, members []Member) (known bool, err error) {
	return preventPromotion(ctx, network{}, cluster, members)
}

func preventPromotion(ctx context.Context, connect connector, cluster Cluster, members []Member) (known bool, err error) {
	excluded := map[int]bool{}
	for _, member := range members {
		connection, err := connect.openServer(ctx, cluster, member)
		if err != nil {
			continue
		}
		err = connection.PreventPromotion(ctx)
		_ = connection.Close() // The reply has been read.
		if err != nil {
			return false, err
		}
		excluded[member.Ordinal] = true
	}
	answered := false
	for _, member := range cluster.Members {
		connection, err := connect.openSentinel(ctx, cluster, member)
		if err != nil {
			continue
		}
		priorities, err := connection.Priorities(ctx)
		_ = connection.Close() // The reply has been read.
		if err != nil {
			return false, err
		}
		answered = true
		for host, priority := range priorities {
			if ordinal, known := cluster.Announced[host]; known && excluded[ordinal] && priority != 0 {
				return false, nil
			}
		}
	}
	return answered, nil
}

// ResetStaleMembership makes a Sentinel forget pods that no longer exist, if one
// still counts them. Sentinels need a majority of all they ever knew to replace
// a failed master, so after a few scale-downs they never could.
//
// It resets one Sentinel per call, and none during a failover, while they
// disagree about the master, or while one is still finding the others again. The
// caller repeats it while busy is true.
func ResetStaleMembership(ctx context.Context, cluster Cluster) (busy bool, err error) {
	return resetStaleMembership(ctx, network{}, cluster)
}

func resetStaleMembership(ctx context.Context, connect connector, cluster Cluster) (busy bool, err error) {
	others := cluster.Replicas - 1
	var stale *Member
	var master Address
	for i, member := range cluster.Members {
		membership, err := askMembership(ctx, connect, cluster, member)
		if err != nil {
			return false, err
		}
		if i == 0 {
			master = membership.Master
		}
		if membership.FailingOver || membership.Master != master {
			return true, nil
		}
		if membership.Replicas < others || membership.OtherSentinels < others {
			return true, nil
		}
		if stale == nil && (membership.Replicas > others || membership.OtherSentinels > others) {
			stale = &member
		}
	}
	if stale == nil {
		return false, nil
	}
	connection, err := connect.openSentinel(ctx, cluster, *stale)
	if err != nil {
		return false, err
	}
	err = connection.Reset(ctx)
	return true, errors.Join(err, connection.Close())
}

func askMembership(ctx context.Context, connect connector, cluster Cluster, member Member) (Membership, error) {
	connection, err := connect.openSentinel(ctx, cluster, member)
	if err != nil {
		return Membership{}, err
	}
	defer func() { _ = connection.Close() }() // Nothing was written.
	return connection.Membership(ctx)
}
