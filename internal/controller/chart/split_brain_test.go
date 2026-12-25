package chart

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/types"

	"github.com/jkratz55/nanaki/internal/naming"
	"github.com/jkratz55/nanaki/internal/testutil/enginetest"
	"github.com/jkratz55/nanaki/internal/testutil/redistest"
)

// splitBrainScript returns the script as the chart renders it.
func splitBrainScript(t *testing.T) string {
	t.Helper()
	builder, in := newBuilder(t), inputFor(t, redistest.NewInstance())
	input, err := BuildValues(in)
	require.NoError(t, err)
	name := types.NamespacedName{Namespace: in.Instance.Namespace, Name: in.Instance.Name}
	objects, err := builder.renderer.Render(t.Context(), name, input, Capabilities{KubeVersion: in.KubeVersion})
	require.NoError(t, err)
	for _, object := range objects {
		if object.GetKind() == "ConfigMap" && object.GetName() == naming.RedisConfigMap(in.Instance.Name) {
			return object.Object["data"].(map[string]any)[splitBrainScriptKey].(string)
		}
	}
	require.Fail(t, "the chart has no such script")
	return ""
}

func TestPatchSplitBrainScript_RefusesUnexpectedFiles(t *testing.T) {
	script := splitBrainScript(t)
	patched, err := PatchSplitBrainScript(script)
	require.NoError(t, err)
	_, err = PatchSplitBrainScript(patched)
	require.ErrorContains(t, err, "obsolete")
	for _, function := range []string{"masterless_now", "confirm_masterless_and_heal", "heal_stale_sentinel"} {
		_, err := PatchSplitBrainScript(strings.ReplaceAll(script, function+"() {", function+"_2() {"))
		assert.ErrorContains(t, err, "0 places", function)
	}
}

// members starts three servers in one container: 0 is the master, and all but 2 have a new
// password already. The script runs beside 2.
const members = `
for i in 0 1 2; do
    echo "127.0.0.1$i orders-cache-announce-$i" >> /etc/hosts
    mkdir -p /tmp/$i
    password=new; follow=''
    [ $i = 2 ] && password=old
    [ $i != 0 ] && follow='--replicaof 127.0.0.10 6379'
    # shellcheck disable=SC2086
    redis-server --bind 127.0.0.1$i --dir /tmp/$i --save '' --requirepass $password --masterauth new $follow > /tmp/$i/log 2>&1 &
done
until redis-cli -h 127.0.0.12 -a old --no-auth-warning info replication | grep -q master_link_status:up; do sleep 0.2; done
`

// Near the end of a rotation, a pod that was not replaced yet cannot see that a replaced one is
// the master.
func TestPatchSplitBrainScript_StandsDownIfThePasswordIsOutdated(t *testing.T) {
	script := splitBrainScript(t)
	patched, err := PatchSplitBrainScript(script)
	require.NoError(t, err)
	for name, tt := range map[string]struct {
		script, password, call, wantRole string
	}{
		"chart":              {script, "old", "heal_stale_sentinel", "master"}, // This is why there is a patch.
		"healing":            {patched, "old", "heal_stale_sentinel", "slave"},
		"promotion":          {patched, "old", "confirm_masterless_and_heal || true", "slave"},
		"nothing is refused": {patched, "new", "heal_stale_sentinel", "slave"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			functions, _, found := strings.Cut(tt.script, "\nidentify_announce_ip\n")
			require.True(t, found, "the functions come first")
			prepare := members
			if tt.password == "new" {
				prepare = strings.Replace(members, "password=old", "password=new", 1)
				prepare = strings.Replace(prepare, "-a old", "-a new", 1)
			}
			output := enginetest.RunScript(t, prepare+"AUTH="+tt.password+`
MASTERLESS_CONFIRMATIONS=1
MASTERLESS_CONFIRM_INTERVAL=1
PROMOTE_SCAN_ATTEMPTS=1
`+functions+"\nINDEX=2\nMASTER=127.0.0.11\n"+tt.call+`
echo "the role is $(redis_cli_at orders-cache-announce-2 role | head -n 1)"
`)
			assert.Contains(t, output, "the role is "+tt.wantRole)
			assert.Equal(t, tt.script == patched && tt.password == "old", strings.Contains(output, "standing down."), output)
		})
	}
}
