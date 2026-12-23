package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jkratz55/nanaki/internal/cli/apiclient"
)

func TestUpdateFlags_Plan_RefusesContradictions(t *testing.T) {
	config := map[string]string{"hz": "10"}
	flags := updateFlags{config: []string{"hz=20"}, unset: []string{"hz"}, isSet: func(string) bool { return false }}
	_, _, err := flags.plan(apiclient.InstanceSpec{Config: &config})
	assert.EqualError(t, err, "hz cannot be set and removed at the same time")
}

func TestUpdateFlags_Plan_LeavesTheSpecAlone(t *testing.T) {
	config := map[string]string{"hz": "10"}
	flags := updateFlags{unset: []string{"hz"}, isSet: func(string) bool { return true }}
	_, _, err := flags.plan(apiclient.InstanceSpec{Config: &config, MemoryMb: 1024})
	assert.Error(t, err, "an empty amount of memory")
	flags.memory = "1Gi"
	request, _, err := flags.plan(apiclient.InstanceSpec{Config: &config, MemoryMb: 1024})
	assert.NoError(t, err)
	assert.Equal(t, &apiclient.ConfigSettings{}, request.Config, "all settings are removed")
	assert.Equal(t, map[string]string{"hz": "10"}, config)
}
