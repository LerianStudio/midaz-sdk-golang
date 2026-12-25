// Package flight shares one detached call among the concurrent callers of a key.
package flight

import (
	"context"
	"errors"
	"sync"
	"time"

	obslog "github.com/LerianStudio/lib-observability/v3/log"
	obsruntime "github.com/LerianStudio/lib-observability/v3/runtime"
)

// hungAfter is the age past which a call is no longer joined. A hung call runs
// to its timeout, so a key holds at most one per hungAfter (six at 30s).
const hungAfter = 5 * time.Second

var errPanicked = errors.New("shared call panicked")

// Group holds the open calls by key. The zero value is ready to use.
type Group struct {
	mu    sync.Mutex
	calls map[string]*call
}

type call struct {
	started time.Time
	done    chan struct{}
	val     string // val and err are set before done is closed
	err     error
}

// Do waits for the call of key, starting fn if none is open or young enough to
// join. fn's context keeps the values of ctx and ends at timeout, even if every
// caller left; gaveUp reports that ctx ended first, and err is ctx.Err().
func (g *Group) Do(ctx context.Context, key string, timeout time.Duration, fn func(context.Context) (string, error)) (val string, gaveUp bool, err error) {
	c := g.join(ctx, key, timeout, fn)

	select {
	case <-ctx.Done():
		return val, true, ctx.Err()
	case <-c.done:
		return c.val, false, c.err
	}
}

func (g *Group) join(ctx context.Context, key string, timeout time.Duration, fn func(context.Context) (string, error)) *call {
	g.mu.Lock()
	defer g.mu.Unlock()

	if c, ok := g.calls[key]; ok && time.Since(c.started) <= hungAfter {
		return c
	}

	// #nosec G118 -- canceled when fn returns.
	callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	c := &call{started: time.Now(), done: make(chan struct{}), err: errPanicked}

	if g.calls == nil {
		g.calls = map[string]*call{}
	}

	g.calls[key] = c

	//nolint:forbidigo // lib-observability/runtime requires a lib-observability logger.
	obsruntime.SafeGoWithContextAndComponent(callCtx, obslog.NewNop(), "midaz-sdk", "auth.shared_call", obsruntime.KeepRunning,
		func(ctx context.Context) {
			defer cancel()
			// Deferred so that a panicking fn still releases its callers.
			defer g.finish(key, c)

			c.val, c.err = fn(ctx)
		})

	return c
}

// finish drops the key only while it still points to c, then releases the callers.
func (g *Group) finish(key string, c *call) {
	g.mu.Lock()
	if g.calls[key] == c {
		delete(g.calls, key)
	}
	g.mu.Unlock()

	close(c.done)
}
