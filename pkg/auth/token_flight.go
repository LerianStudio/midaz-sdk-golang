package auth

import (
	"context"
	"net/http"
	"sync"
)

// tokenFlight is one exchange in progress for one cache key.
type tokenFlight struct {
	cancel  context.CancelFunc
	waiters int // guarded by tokenFlightsMu
	done    chan struct{}
	token   string // token and err are set before done is closed
	err     error
}

var (
	tokenFlightsMu sync.Mutex
	tokenFlights   = map[string]*tokenFlight{}
)

// joinTokenFlight returns the open exchange of cacheKey, starting one if none.
// The caller waits on done and calls leave if it gives up first.
func joinTokenFlight(ctx context.Context, cacheKey string, accessMgr AccessManager, httpClient *http.Client) *tokenFlight {
	tokenFlightsMu.Lock()
	defer tokenFlightsMu.Unlock()

	if flight, ok := tokenFlights[cacheKey]; ok {
		flight.waiters++
		return flight
	}

	// Detached from the starting caller: its cancel or deadline must not fail
	// the callers that joined.
	flightCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), accessManagerTokenRequestTimeout)
	flight := &tokenFlight{cancel: cancel, waiters: 1, done: make(chan struct{})}
	tokenFlights[cacheKey] = flight

	go flight.run(flightCtx, cacheKey, accessMgr, httpClient)

	return flight
}

func (f *tokenFlight) run(ctx context.Context, cacheKey string, accessMgr AccessManager, httpClient *http.Client) {
	defer f.cancel()

	// A caller can miss the cache just before the previous flight fills it.
	if token, ok := loadCachedToken(cacheKey); ok {
		f.token = token
	} else if resp, err := requestAccessManagerToken(ctx, accessMgr, httpClient); err != nil {
		f.err = err
	} else {
		storeCachedToken(cacheKey, resp)
		f.token = resp.AccessToken
	}

	tokenFlightsMu.Lock()
	if tokenFlights[cacheKey] == f {
		delete(tokenFlights, cacheKey)
	}
	tokenFlightsMu.Unlock()

	close(f.done)
}

// leave closes the flight to new callers, since it may be hung, and cancels it
// once nobody waits, so it frees its connection.
func (f *tokenFlight) leave(cacheKey string) {
	tokenFlightsMu.Lock()
	defer tokenFlightsMu.Unlock()

	if tokenFlights[cacheKey] == f {
		delete(tokenFlights, cacheKey)
	}

	if f.waiters--; f.waiters == 0 {
		f.cancel()
	}
}
