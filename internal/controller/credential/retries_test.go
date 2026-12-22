package credential

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/clock"
)

func TestRetries_WaitLongerEachTime(t *testing.T) {
	now := clock.NewFake(time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC))
	attempts := newRetries(now)
	credential := &v1alpha1.InstanceCredential{ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: "orders", UID: "1", Generation: 1}}
	assert.Zero(t, attempts.wait(credential))

	var waits []time.Duration
	for i := range 9 {
		wait, isFirst := attempts.failed(credential)
		assert.Equal(t, i == 0, isFirst)
		assert.Equal(t, wait, attempts.wait(credential))
		now.Advance(wait)
		assert.Zero(t, attempts.wait(credential))
		waits = append(waits, wait/time.Second)
	}
	assert.Equal(t, []time.Duration{5, 10, 20, 40, 80, 160, 320, 600, 600}, waits)
}

func TestRetries_StartAgain(t *testing.T) {
	attempts := newRetries(clock.NewFake(time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)))
	credential := &v1alpha1.InstanceCredential{ObjectMeta: metav1.ObjectMeta{Namespace: "redis", Name: "orders", UID: "1", Generation: 1}}
	for name, change := range map[string]func(){
		"a corrected spec":          func() { credential.Generation++ },
		"a new password":            func() { credential.Status.PasswordVersion++ },
		"a successor":               func() { credential.UID = "2" },
		"one that did succeed once": func() { attempts.forget(nameOf(credential)) },
	} {
		t.Run(name, func(t *testing.T) {
			attempts.failed(credential)
			assert.Positive(t, attempts.wait(credential))
			change()
			assert.Zero(t, attempts.wait(credential))
			_, isFirst := attempts.failed(credential)
			assert.True(t, isFirst)
		})
	}
	assert.Len(t, attempts.entries, 1)
}
