package edit

import (
	"testing"

	"github.com/oapi-codegen/nullable"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

func TestSet(t *testing.T) {
	e, name := Update(), "old"
	Set(e, "name", &name, nil)
	Set(e, "name", &name, new("old"))
	assert.False(t, e.HasChanges())
	Set(e, "name", &name, new("new"))
	assert.Equal(t, "new", name)
	assert.True(t, e.HasChanges())
	assert.Equal(t, []audit.Detail{audit.Change("name", "old", "new")}, e.Details())
	assert.NoError(t, e.Err())
}

func TestSet_WhenCreating(t *testing.T) {
	e, name := Create(), ""
	assert.True(t, e.HasChanges(), "even if everything is a default")
	Set(e, "name", &name, new("new"))
	assert.Equal(t, []audit.Detail{audit.Value("name", "new")}, e.Details())
}

func TestSetOnce(t *testing.T) {
	code := ""
	e := Create()
	SetOnce(e, "code", &code, new("CC-1"))
	require.NoError(t, e.Err())

	e = Update()
	SetOnce(e, "code", &code, new("CC-1"))
	require.NoError(t, e.Err(), "the same value is fine")
	SetOnce(e, "code", &code, new("CC-2"))
	assert.Equal(t, "CC-1", code)
	var refused *problem.Error
	require.ErrorAs(t, e.Err(), &refused)
	assert.Equal(t, []instancespec.FieldError{
		{Field: "code", Code: instancespec.CodeImmutableField, Message: `cannot be changed from "CC-1"`},
	}, refused.Fields)
}

func TestSetOptional(t *testing.T) {
	var limit *int64
	e := Update()
	SetOptional(e, "min", &limit, nil)
	SetOptional(e, "min", &limit, nullable.NewNullNullable[int64]())
	assert.False(t, e.HasChanges())
	SetOptional(e, "min", &limit, nullable.NewNullableWithValue[int64](0))
	require.NotNil(t, limit)
	SetOptional(e, "min", &limit, nullable.NewNullNullable[int64]())
	assert.Nil(t, limit)
	assert.Equal(t, []audit.Detail{audit.Change("min", "", "0"), audit.Change("min", "0", "")}, e.Details())
}

func TestSetOptional_EmptyTextIsNotNull(t *testing.T) {
	var pattern *string
	e := Update()
	SetOptional(e, "pattern", &pattern, nullable.NewNullableWithValue(""))
	assert.NotNil(t, pattern)
}

func TestSetList(t *testing.T) {
	list := []string{"a"}
	e := Update()
	SetList(e, "list", &list, nil)
	SetList(e, "list", &list, &[]string{"a"})
	assert.False(t, e.HasChanges())
	SetList(e, "list", &list, &[]string{"b", "a"})
	assert.Equal(t, []string{"b", "a"}, list)
	assert.Equal(t, []audit.Detail{audit.Change("list", []string{"a"}, []string{"b", "a"})}, e.Details())
}

func TestEdit_RequireLine(t *testing.T) {
	for value, want := range map[string]instancespec.Code{
		"Zahlungen für Äpfel": "", " ": problem.FieldRequired, "a\nb": problem.FieldInvalid,
		"a name that is too long": problem.FieldTooLong, "\xff": problem.FieldInvalid,
	} {
		e := Create()
		e.RequireLine("name", value, 20)
		if want == "" {
			assert.NoError(t, e.Err())
			continue
		}
		var refused *problem.Error
		require.ErrorAs(t, e.Err(), &refused, "%q", value)
		assert.Equal(t, want, refused.Fields[0].Code, "%q", value)
	}
}
