package flight

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

// A young call outlives the caller that started it: it is not canceled, and the
// next caller joins it.
func TestGroup_CallOutlivesItsCallers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var group Group

		release := make(chan struct{})

		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()

		_, gaveUp, err := group.Do(ctx, "k", time.Minute, func(ctx context.Context) (string, error) {
			select {
			case <-release:
				return "old", nil
			case <-ctx.Done():
				return "", ctx.Err()
			}
		})
		require.True(t, gaveUp)
		require.ErrorIs(t, err, context.DeadlineExceeded)

		go func() {
			synctest.Wait()
			close(release)
		}()

		val, gaveUp, err := group.Do(context.Background(), "k", time.Minute, func(context.Context) (string, error) {
			return "new", nil
		})
		require.False(t, gaveUp)
		require.NoError(t, err)
		require.Equal(t, "old", val)
	})
}
