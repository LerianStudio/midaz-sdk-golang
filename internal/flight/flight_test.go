package flight

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

// A call that ignores its cancellation must still not be joined once its last
// caller gave up.
func TestGroup_AbandonedCallIsNotJoined(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var group Group

		release := make(chan struct{})
		defer close(release)

		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()

		_, gaveUp, err := group.Do(ctx, "k", time.Minute, func(context.Context) (string, error) {
			<-release

			return "old", nil
		})
		require.True(t, gaveUp)
		require.ErrorIs(t, err, context.DeadlineExceeded)

		val, gaveUp, err := group.Do(context.Background(), "k", time.Minute, func(context.Context) (string, error) {
			return "new", nil
		})
		require.False(t, gaveUp)
		require.NoError(t, err)
		require.Equal(t, "new", val)
	})
}
