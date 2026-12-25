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

const (
	// hungAfter is the age past which a call is no longer joined.
	hungAfter = 5 * time.Second
	// abandonGrace bounds how long the last caller waits for the call it
	// canceled, so what that call was waiting on is released first.
	abandonGrace = 100 * time.Millisecond
)

var errUnfinished = errors.New("shared call did not finish")

// Group holds the open calls by key. The zero value is ready to use.
type Group struct {
	mu    sync.Mutex
	calls map[string]*call
}

type call struct {
	cancel  context.CancelFunc
	started time.Time
	waiters int // guarded by Group.mu
	done    chan struct{}
	val     string // val and err are set before done is closed
	err     error
}

// Do waits for the call of key, starting fn if none is open or young enough to
// join. fn's context keeps the values of ctx and ends at timeout, or once every
// caller gave up; gaveUp reports that ctx ended first, and err is ctx.Err().
func (g *Group) Do(ctx context.Context, key string, timeout time.Duration, fn func(context.Context) (string, error)) (val string, gaveUp bool, err error) {
	c := g.join(ctx, key, timeout, fn)

	select {
	case <-ctx.Done():
		g.leave(key, c)

		return val, true, ctx.Err()
	case <-c.done:
		return c.val, false, c.err
	}
}

func (g *Group) join(ctx context.Context, key string, timeout time.Duration, fn func(context.Context) (string, error)) *call {
	g.mu.Lock()
	defer g.mu.Unlock()

	if c, ok := g.calls[key]; ok && time.Since(c.started) <= hungAfter {
		c.waiters++
		return c
	}

	// #nosec G118 -- canceled by finish, or by the last caller to leave.
	callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	c := &call{cancel: cancel, started: time.Now(), waiters: 1, done: make(chan struct{}), err: errUnfinished}

	if g.calls == nil {
		g.calls = map[string]*call{}
	}

	g.calls[key] = c

	//nolint:forbidigo // lib-observability/runtime requires a lib-observability logger.
	obsruntime.SafeGoWithContextAndComponent(callCtx, obslog.NewNop(), "midaz-sdk", "auth.shared_call", obsruntime.KeepRunning,
		func(ctx context.Context) {
			// Deferred so that a panicking fn still releases its callers.
			defer g.finish(key, c)

			c.val, c.err = fn(ctx)
		})

	return c
}

func (g *Group) finish(key string, c *call) {
	g.mu.Lock()
	g.forget(key, c)
	g.mu.Unlock()

	c.cancel()
	close(c.done)
}

// leave cancels a call nobody waits on, so it frees its connection.
func (g *Group) leave(key string, c *call) {
	g.mu.Lock()
	c.waiters--
	last := c.waiters == 0

	if last {
		g.forget(key, c)
	}

	g.mu.Unlock()

	if !last {
		return
	}

	c.cancel()

	select {
	case <-c.done:
	case <-time.After(abandonGrace):
	}
}

// forget drops the key only while it still points to c. g.mu must be held.
func (g *Group) forget(key string, c *call) {
	if g.calls[key] == c {
		delete(g.calls, key)
	}
}
