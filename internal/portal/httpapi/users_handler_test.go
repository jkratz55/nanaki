package httpapi

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jkratz55/nanaki/internal/portal/httpapi/apigen"
)

func TestUsersHandler(t *testing.T) {
	r := start(t)
	ada := r.userID(t, "ada@example.com")
	team := r.create(t, "/teams", object{"slug": "payments", "name": "Payments"})
	for _, email := range []string{"ada@example.com", "grace@example.com"} {
		body := object{"email": email, "role": "member"}
		require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodPost, "/teams/"+team+"/members", body, nil).status)
	}
	list := func(query string) (list apigen.UserList) {
		require.Equal(t, http.StatusOK, r.call(t, administrator, http.MethodGet, "/admin/users"+query, nil, &list).status)
		return list
	}
	all := list("")
	require.Len(t, all.Items, 3)
	assert.Equal(t, "ada@example.com", all.Items[0].Email)
	assert.Equal(t, 1, all.Items[0].TeamCount)
	assert.False(t, all.Items[0].Pending)
	assert.NotNil(t, all.Items[0].LastLoginAt)
	assert.True(t, all.Items[1].Pending, "has never signed in")
	assert.Equal(t, "root@example.com", list("?isAdmin=true").Items[0].Email)
	assert.Equal(t, 2, list("?isAdmin=false").Total)
	assert.Equal(t, "grace@example.com", list("?q=GRACE").Items[0].Email)
	second := list("?page=2&pageSize=2")
	assert.Equal(t, 3, second.Total)
	require.Len(t, second.Items, 1)
	assert.Equal(t, "root@example.com", second.Items[0].Email)

	var user apigen.User
	require.Equal(t, http.StatusOK,
		r.call(t, administrator, http.MethodPatch, "/admin/users/"+ada, object{"isAdmin": true}, &user).status)
	assert.True(t, user.IsAdmin)
	assert.Equal(t, 1, user.TeamCount)
	assert.Equal(t, http.StatusOK, r.call(t, "ada@example.com", http.MethodGet, "/admin/users", nil, nil).status, "at once")
	r.refused(t, administrator, http.MethodPatch, "/admin/users/"+uuid.NewString(), object{"isAdmin": true}, http.StatusNotFound)
}
