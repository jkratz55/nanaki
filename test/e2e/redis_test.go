package e2e

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jkratz55/nanaki/api/v1alpha1"
	"github.com/jkratz55/nanaki/internal/cli/apiclient"
	"github.com/jkratz55/nanaki/internal/foreignapi"
	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/test/e2e/stack"
)

const (
	redisNamespace = "redis"

	// longestPause is how long an application may be unable to write while the master changes. It
	// is about four seconds (SPEC §8.7.4); the rest is for a busy machine.
	longestPause = 20 * time.Second
)

// anyAddress returns the address of one of the pods.
func anyAddress(t *testing.T, pods map[string]corev1.Pod) string {
	t.Helper()
	for _, pod := range pods {
		if pod.DeletionTimestamp == nil && pod.Status.PodIP != "" {
			return pod.Status.PodIP
		}
	}
	require.Fail(t, "there is no pod with an address")
	return ""
}

func TestRedis_Lifecycle(t *testing.T) {
	t.Parallel()
	s := stack.Use(t)
	request := stack.NewRedis("life")
	request.Version = "8.10.5"
	instance := s.Provision(t, request)
	ready := instance.AwaitReady(t, stack.HasReplicas(3))
	password := instance.Password(t)
	primary := instance.Access(t, password)
	readOnly := primary
	readOnly.Host, readOnly.Port = ready.Connection.ReadOnly.Host, ready.Connection.ReadOnly.Port
	run := func(access stack.Access, command string) string {
		answer, err := s.Redis(t.Context(), access, command)
		require.NoError(t, err)
		return answer
	}
	stack.Await(t, 10*time.Second, "the master takes a value", func(context.Context) error {
		if answer := run(primary, "SET greeting hello"); answer != "OK" { // A single connection may be cut.
			t.Logf("the first answer was %q", answer)
			return errors.New(answer)
		}
		return nil
	})
	assert.Contains(t, run(readOnly, "SET greeting bye"), "READONLY")
	stack.Await(t, 10*time.Second, "the replicas have the value", func(context.Context) error {
		if answer := run(readOnly, "GET greeting"); answer != "hello" {
			return fmt.Errorf("they have %q", answer)
		}
		return nil
	})
	stranger := primary
	stranger.Password = "wrong"
	assert.Contains(t, run(stranger, "GET greeting"), "WRONGPASS")

	epoch := failoversOf(t, instance)
	writer := startWriter(t, s, primary)
	change := instance.Update(t, apiclient.UpdateInstanceRequest{Version: new("8.12.2")})
	s.AwaitChange(t, change.ID, apiclient.ChangeRequestStatusApplied)
	instance.AwaitReady(t, stack.HasVersion("8.12.2"), stack.HasReplicas(3))
	writer.check(t)
	assert.Equal(t, epoch+1, failoversOf(t, instance), "the master changes exactly once")

	restartAndCheck(t, instance)
	assert.Equal(t, epoch+2, failoversOf(t, instance), "the master changes exactly once")
	resource := &v1alpha1.RedisInstance{}
	require.NoError(t, s.Kube.Get(t.Context(), client.ObjectKey{Namespace: redisNamespace, Name: instance.Name}, resource))
	assert.NotEmpty(t, resource.Status.ObservedRestartRequest)
	assert.Equal(t, resource.Annotations[naming.AnnotationRestartRequestedAt], resource.Status.ObservedRestartRequest)
	assert.Equal(t, "hello", run(primary, "GET greeting"))

	instance.Operate(t, apiclient.CreateOperationRequestKindFlush, nil)
	assert.Equal(t, "0", run(primary, "DBSIZE"))

	for _, replicas := range []int{5, 3} {
		change := instance.Update(t, apiclient.UpdateInstanceRequest{Replicas: &replicas})
		s.AwaitChange(t, change.ID, apiclient.ChangeRequestStatusApplied)
		instance.AwaitReady(t, stack.HasReplicas(replicas))
		stack.Await(t, 2*time.Minute, fmt.Sprintf("Sentinel knows %d members", replicas), func(context.Context) error {
			master := sentinelsView(t, instance)
			others := strconv.Itoa(replicas - 1)
			if master["num-slaves"] != others || master["num-other-sentinels"] != others {
				return fmt.Errorf("it knows %s replicas and %s other Sentinels", master["num-slaves"], master["num-other-sentinels"])
			}
			return nil
		})
	}

	instance.Delete(t, nil)
	assert.Empty(t, instance.Pods(t))
	claims, err := instance.Claims(t.Context())
	require.NoError(t, err)
	assert.Empty(t, claims)
}

// sentinelsView returns what a Sentinel knows about the master.
func sentinelsView(t *testing.T, instance *stack.Instance) map[string]string {
	t.Helper()
	found, isSentinel := instance.Diagnose(t, apiclient.DiagnosticKindSentinel).(apiclient.SentinelDiagnostic)
	require.True(t, isSentinel)
	return found.Data.Master
}

// failoversOf returns a number that Sentinel increases with every failover.
func failoversOf(t *testing.T, instance *stack.Instance) int {
	t.Helper()
	epoch, err := strconv.Atoi(sentinelsView(t, instance)["config-epoch"])
	require.NoError(t, err)
	return epoch
}

// writer is an application that writes all the time and remembers what was acknowledged.
type writer struct {
	suite     *stack.Suite
	access    stack.Access
	directory string
}

func startWriter(t *testing.T, s *stack.Suite, access stack.Access) writer {
	t.Helper()
	w := writer{suite: s, access: access, directory: "/tmp/" + strings.ReplaceAll(strings.ToLower(t.Name()), "/", "-")}
	// Each value needs a connection of its own, like in an application that connects again after
	// an error. The pod has 28,000 ports for connections to one address, and each is blocked for a
	// minute, so without a pause it runs out of them on a fast machine.
	script := fmt.Sprintf(`rm -rf %[1]s && mkdir -p %[1]s && cat > %[1]s/run.sh <<'END'
i=0
while [ ! -e %[1]s/stop ]; do
	i=$((i+1))
	[ "$(%[2]s SET written:$i $i 2>&1)" = OK ] && echo "$i $(date +%%s)" >> %[1]s/acknowledged
	sleep 0.005
done
END
nohup sh %[1]s/run.sh > /dev/null 2>&1 &`, w.directory, access.Command())
	_, err := s.Shell(t.Context(), stack.Applications, script)
	require.NoError(t, err)
	return w
}

// check stops the writer. Everything that was acknowledged has to be there, and there must not
// have been a long pause.
func (w writer) check(t *testing.T) {
	t.Helper()
	output, err := w.suite.Shell(t.Context(), stack.Applications, "touch "+w.directory+"/stop; sleep 6; cat "+w.directory+"/acknowledged")
	require.NoError(t, err)
	lines := strings.Split(output, "\n")
	require.Greater(t, len(lines), 100, "it has been writing")
	var last, longest int64
	for _, line := range lines {
		_, second, _ := strings.Cut(line, " ")
		at, err := strconv.ParseInt(second, 10, 64)
		require.NoError(t, err)
		if last != 0 {
			longest = max(longest, at-last)
		}
		last = at
	}
	assert.LessOrEqual(t, time.Duration(longest)*time.Second, longestPause)
	missing, err := w.suite.Shell(t.Context(), stack.Applications, fmt.Sprintf(
		`cut -d' ' -f1 %s/acknowledged | sed 's/^/EXISTS written:/' | %s | grep -c '^0$' || true`, w.directory, w.access.Command()))
	require.NoError(t, err)
	assert.Equal(t, "0", missing, "acknowledged writes were lost")
	t.Logf("%d writes were acknowledged, with a pause of at most %d s", len(lines), longest)
}

func TestRedis_TLS(t *testing.T) {
	t.Parallel()
	s := stack.Use(t)
	request := stack.NewRedis("secure")
	request.TLS = new(true)
	instance := s.Provision(t, request)
	ready := instance.AwaitReady(t, func(found apiclient.InstanceDetail) error {
		if found.Connection.CaPem == nil {
			return errors.New("the certificate authority is not known yet")
		}
		return nil
	})
	access := instance.Access(t, instance.Password(t))
	for _, port := range []int{portRedis, portReadOnly} {
		_, err := s.Certificate(t.Context(), redisNamespace, "service/"+naming.RedisProxy(instance.Name), port,
			ready.Connection.Primary.Host, *ready.Connection.CaPem)
		assert.NoError(t, err, "port %d has a certificate for the name of the Service", port)
		access.Port, access.TLS = port, true
		answer, err := s.Redis(t.Context(), access, "PING")
		require.NoError(t, err)
		assert.Equal(t, "PONG", answer)
		access.TLS = false
		answer, err = s.Redis(t.Context(), access, "PING")
		require.NoError(t, err)
		assert.NotContains(t, answer, "PONG", "port %d answers without TLS", port)
	}

	servers, proxies := instance.Pods(t), instance.Proxies(t)
	change := instance.Update(t, apiclient.UpdateInstanceRequest{TLS: new(false), AcknowledgeTLSChange: new(true)})
	s.AwaitChange(t, change.ID, apiclient.ChangeRequestStatusApplied)
	stack.Await(t, 5*time.Minute, "all proxies are replaced", func(context.Context) error {
		current := instance.Proxies(t)
		for name := range proxies {
			if _, isThere := current[name]; isThere {
				return fmt.Errorf("%s is still there", name)
			}
		}
		return nil
	})
	instance.AwaitReady(t)
	assertSamePods(t, servers, instance.Pods(t))
	access.Port, access.TLS = portRedis, false
	answer, err := s.Redis(t.Context(), access, "PING")
	require.NoError(t, err)
	assert.Equal(t, "PONG", answer)
	stack.Await(t, time.Minute, "certificate and keys are gone", func(ctx context.Context) error {
		return errors.Join(
			s.IsGone(ctx, foreignapi.NewCertificate(), redisNamespace, naming.Certificate(instance.Name)),
			s.IsGone(ctx, &corev1.Secret{}, redisNamespace, naming.CertificateSecret(instance.Name)),
			s.IsGone(ctx, &corev1.Secret{}, redisNamespace, naming.RedisProxyCertificateSecret(instance.Name)))
	})
}

func assertSamePods(t *testing.T, before, after map[string]corev1.Pod) {
	t.Helper()
	assert.Len(t, after, len(before))
	for name, pod := range before {
		assert.Equal(t, pod.UID, after[name].UID, "%s was replaced", name)
	}
}

func TestRedis_Rotation(t *testing.T) {
	t.Parallel()
	s := stack.Use(t)
	instance := s.Provision(t, stack.NewRedis("rotate"))
	instance.AwaitReady(t)
	old := instance.Password(t)
	ping := func(password string) string {
		answer, err := s.Redis(t.Context(), instance.Access(t, password), "PING")
		require.NoError(t, err)
		return answer
	}
	require.Equal(t, "PONG", ping(old))
	writer := startWriter(t, s, instance.Access(t, old))

	operation := instance.Operate(t, apiclient.CreateOperationRequestKindRotateCredentials, nil)
	result, err := operation.Result.AsRotateCredentialsResult()
	require.NoError(t, err)
	require.NotNil(t, result.FinalizeAfter)
	fresh := instance.Password(t)
	require.NotEqual(t, old, fresh)
	for time.Until(*result.FinalizeAfter) > 15*time.Second {
		assert.Equal(t, "PONG", ping(old))
		assert.Equal(t, "PONG", ping(fresh))
		time.Sleep(5 * time.Second)
	}
	writer.check(t)
	for name := range instance.Proxies(t) {
		log, err := s.Kubectl(t.Context(), "logs", "--namespace", redisNamespace, name)
		require.NoError(t, err)
		assert.NotContains(t, log, "bk_redis_master has no server available", name)
	}

	stack.Await(t, 12*time.Minute, "the rotation is finished", func(ctx context.Context) error {
		found, err := instance.TryGet(ctx)
		if err == nil && found.Credentials.RotationPhase != "" {
			err = fmt.Errorf("it is in the phase %s", found.Credentials.RotationPhase)
		}
		return err
	})
	instance.AwaitReady(t)
	assert.Contains(t, ping(old), "WRONGPASS")
	assert.Equal(t, "PONG", ping(fresh))
}

// TestRedis_RecreatesItsStatefulSet covers the suite "StatefulSet recreation". Growing volumes
// depends on it (SPEC §8.8).
func TestRedis_RecreatesItsStatefulSet(t *testing.T) {
	t.Parallel()
	s := stack.Use(t)
	instance := s.Provision(t, stack.NewRedis("orphan"))
	instance.AwaitReady(t)
	pods := instance.Pods(t)
	key := client.ObjectKey{Namespace: redisNamespace, Name: naming.RedisStatefulSet(instance.Name)}
	old, current := &appsv1.StatefulSet{}, &appsv1.StatefulSet{}
	require.NoError(t, s.Kube.Get(t.Context(), key, old))
	require.NoError(t, s.Kube.Delete(t.Context(), old, client.PropagationPolicy(metav1.DeletePropagationOrphan)))
	stack.Await(t, 2*time.Minute, "there is another StatefulSet with the same pods", func(ctx context.Context) error {
		if err := s.Kube.Get(ctx, key, current); err != nil {
			return err
		}
		status := current.Status
		if current.UID == old.UID || status.ReadyReplicas != 3 || status.UpdateRevision == "" || status.CurrentRevision != status.UpdateRevision {
			return fmt.Errorf("its status is %+v", status)
		}
		return nil
	})
	assert.Equal(t, old.Status.UpdateRevision, current.Status.UpdateRevision)
	// If it wanted to replace pods, it would have begun by now.
	time.Sleep(30 * time.Second)
	instance.AwaitReady(t)
	assertSamePods(t, pods, instance.Pods(t))
}
