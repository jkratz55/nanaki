package httpapi

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

func TestNewPaging(t *testing.T) {
	assert.Equal(t, paging{number: 1, size: 25}, newPaging(nil, nil))
	assert.Equal(t, paging{number: 3, size: 10}, newPaging(new(3), new(10)))
}

func TestPageOf(t *testing.T) {
	rows := []int{1, 2, 3, 4, 5}
	assert.Equal(t, []int{1, 2}, pageOf(paging{1, 2}, rows))
	assert.Equal(t, []int{5}, pageOf(paging{3, 2}, rows))
	beyond := pageOf(paging{4, 2}, rows)
	assert.Empty(t, beyond)
	assert.NotNil(t, beyond)
}

func TestConvert_IsNeverNil(t *testing.T) {
	assert.NotNil(t, convert(nil, func(int) string { return "" }))
}

func TestOptionalID(t *testing.T) {
	assert.Nil(t, optionalID(nil))
	id := uuid.New()
	assert.Equal(t, id.String(), *optionalID(&id))
}
