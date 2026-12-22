package sentinel

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPreventPromotion_WaitsUntilEverySentinelKnows(t *testing.T) {
	fake := newFakeCluster()
	for _, pod := range fake.pods {
		pod.priorities = map[string]int{announced(1): 100, announced(2): 0}
	}
	cluster := fake.cluster()
	doomed := []Member{cluster.Members[2]}
	known, err := preventPromotion(t.Context(), fake, cluster, doomed)
	require.NoError(t, err)
	assert.True(t, known, "pod 1 may be promoted")
	assert.True(t, fake.pods[2].unwilling)
	assert.False(t, fake.pods[1].unwilling)

	fake.pods[1].priorities = map[string]int{announced(2): 100}
	known, err = preventPromotion(t.Context(), fake, cluster, doomed)
	require.NoError(t, err)
	assert.False(t, known, "the Sentinel of pod 1 does not know yet")

	// Scaling down is a way of getting rid of a broken pod.
	fake.pods[2].down = true
	known, err = preventPromotion(t.Context(), fake, cluster, doomed)
	require.NoError(t, err)
	assert.True(t, known)
}

func TestResetStaleMembership_OneAfterTheOther(t *testing.T) {
	fake := newFakeCluster()
	complete, stale := Membership{Replicas: 2, OtherSentinels: 2}, Membership{Replicas: 4, OtherSentinels: 2}
	recovering := Membership{Replicas: 2, OtherSentinels: 1}
	failingOver := Membership{Replicas: 4, OtherSentinels: 2, FailingOver: true}
	disagreeing := Membership{Replicas: 2, OtherSentinels: 2, Master: Address{Host: announced(1)}}
	for _, step := range []struct {
		membership [3]Membership
		busy       bool
		log        []string
	}{
		{[3]Membership{complete, failingOver, stale}, true, nil},
		{[3]Membership{complete, stale, disagreeing}, true, nil},
		{[3]Membership{complete, stale, stale}, true, []string{"reset 1"}},
		{[3]Membership{complete, recovering, stale}, true, []string{"reset 1"}},
		{[3]Membership{complete, complete, stale}, true, []string{"reset 1", "reset 2"}},
		{[3]Membership{complete, complete, complete}, false, []string{"reset 1", "reset 2"}},
	} {
		for i, membership := range step.membership {
			fake.pods[i].membership = membership
		}
		busy, err := resetStaleMembership(t.Context(), fake, fake.cluster())
		require.NoError(t, err)
		assert.Equal(t, step.busy, busy)
		assert.Equal(t, step.log, fake.log)
	}
	fake.pods[0].down = true
	_, err := resetStaleMembership(t.Context(), fake, fake.cluster())
	assert.Error(t, err, "nobody knows what the Sentinel of pod 0 counts")
}
