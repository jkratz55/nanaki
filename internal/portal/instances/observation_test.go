package instances

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jkratz55/nanaki/internal/agentpb"
)

func TestDecodeObserved(t *testing.T) {
	message := &agentpb.Instance{Version: "8.2.1", ObservedAt: timestamppb.New(time.Unix(1, 0)), Phase: agentpb.Phase_PHASE_READY}
	document, err := encodeObserved(message)
	require.NoError(t, err)
	assert.NotNil(t, message.GetObservedAt(), "the message itself is not changed")
	decoded, err := DecodeObserved(document)
	require.NoError(t, err)
	assert.Equal(t, "8.2.1", decoded.GetVersion())
	assert.Nil(t, decoded.GetObservedAt())

	decoded, err = DecodeObserved(nil)
	assert.NoError(t, err)
	assert.Nil(t, decoded)
	decoded, err = DecodeObserved([]byte(`{"version": "1", "fromTheFuture": 1}`))
	assert.NoError(t, err)
	assert.Equal(t, "1", decoded.GetVersion())
	_, err = DecodeObserved([]byte(`[]`))
	assert.ErrorContains(t, err, "decode a stored instance")
}

func TestIsSameObservation(t *testing.T) {
	assert.True(t, isSameObservation([]byte(`{"version":"1","image":"a"}`), []byte(`{ "image": "a", "version": "1" }`)))
	assert.False(t, isSameObservation([]byte(`{"version":"1"}`), []byte(`{"version":"2"}`)))
	assert.False(t, isSameObservation([]byte(`[]`), []byte(`{}`)))
	assert.False(t, isSameObservation([]byte(`{}`), []byte(`[]`)))
}
