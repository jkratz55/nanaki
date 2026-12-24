package instances

import (
	"reflect"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/instancespec/instancespectest"
)

func TestCompare(t *testing.T) {
	before, after := instancespectest.DragonflySpec(), instancespectest.DragonflySpec()
	assert.Empty(t, Compare(&before, &after))
	after.MemoryMb = 16384
	after.Config = map[string]string{"slowlog_max_len": "100"}
	after.Dragonfly.Snapshot.Cron = ""
	after.Dragonfly.Tiering = &instancespec.TieringOptions{StorageGb: 100, StorageClassName: "fast"}
	assert.Equal(t, []Difference{
		{Field: "memoryMb", From: 8192, To: 16384},
		{Field: "dragonfly.snapshot.cron", From: "0 */6 * * *", To: ""},
		{Field: "dragonfly.tiering.storageGb", To: 100},
		{Field: "dragonfly.tiering.storageClassName", To: "fast"},
		{Field: "config.slowlog_max_len", To: "100"},
		{Field: "config.cache_mode", From: "true"},
	}, Compare(&before, &after))
}

func TestCompare_WithNothing(t *testing.T) {
	spec := instancespectest.RedisSpec()
	all := Compare(nil, &spec)
	assert.Len(t, all, 12)
	assert.Equal(t, Difference{Field: "engine", To: "redis"}, all[0])
	assert.Len(t, Compare(&spec, nil), 12)
	assert.Empty(t, Compare(nil, nil))
}

// A field that Compare does not know could not be changed: a request for it would seem to
// change nothing.
func TestCompare_KnowsEveryField(t *testing.T) {
	leaves := 0
	// visit sets one field after another in a copy of what is in a spec, and compares.
	var visit func(path string, index []int, kind reflect.Type)
	visit = func(path string, index []int, kind reflect.Type) {
		if kind.Kind() == reflect.Pointer {
			kind = kind.Elem()
		}
		if kind.Kind() == reflect.Struct {
			for i := range kind.NumField() {
				visit(path+"."+kind.Field(i).Name, append(slices.Clone(index), i), kind.Field(i).Type)
			}
			return
		}
		leaves++
		before, after := completeSpec(), completeSpec()
		field := reflect.ValueOf(&after).Elem()
		for _, i := range index {
			field = reflect.Indirect(field).Field(i)
		}
		switch field.Kind() {
		case reflect.String:
			field.SetString("changed")
		case reflect.Int:
			field.SetInt(4711)
		case reflect.Bool:
			field.SetBool(!field.Bool())
		case reflect.Map:
			field.Set(reflect.ValueOf(map[string]string{"changed": "yes"}))
		default:
			require.Fail(t, "this test has to learn about the type of "+path)
		}
		if path != ".SpecVersion" { // Says how to read a spec, and is not a property of the instance.
			assert.NotEmpty(t, Compare(&before, &after), "Compare does not notice a change of %s", path)
		}
	}
	visit("", nil, reflect.TypeFor[instancespec.InstanceSpec]())
	assert.Greater(t, leaves, 15)
}

// completeSpec has everything that a spec can have, even what no instance has together.
func completeSpec() instancespec.InstanceSpec {
	spec := instancespectest.DragonflySpec()
	spec.Redis = instancespectest.RedisSpec().Redis
	spec.Dragonfly.Tiering = &instancespec.TieringOptions{StorageGb: 100, StorageClassName: "fast"}
	return spec
}
