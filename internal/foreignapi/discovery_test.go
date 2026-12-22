package foreignapi

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// lister gives one answer to everything.
type lister struct {
	kind string
	err  error
}

func (l lister) ServerResourcesForGroupVersion(string) (*metav1.APIResourceList, error) {
	if l.err != nil {
		return nil, l.err
	}
	return &metav1.APIResourceList{APIResources: []metav1.APIResource{{Kind: l.kind}}}, nil
}

func TestHasKind(t *testing.T) {
	tests := []struct {
		name      string
		lister    lister
		want      bool
		wantError string
	}{
		{name: "known", lister: lister{kind: "Dragonfly"}, want: true},
		{name: "another kind of the group", lister: lister{kind: "Hornet"}},
		{name: "unknown group", lister: lister{err: apierrors.NewNotFound(schema.GroupResource{}, "")}},
		{name: "no answer", lister: lister{err: errors.New("connection refused")}, wantError: "look for Dragonfly in dragonflydb.io/v1alpha1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found, err := HasKind(tt.lister, DragonflyGVK)
			assert.Equal(t, tt.want, found)
			if tt.wantError != "" {
				assert.ErrorContains(t, err, tt.wantError)
				return
			}
			assert.NoError(t, err)
		})
	}
}
