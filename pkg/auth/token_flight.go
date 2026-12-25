package auth

import (
	"context"
	"net/http"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/flight"
)

// tokenFlights shares one token exchange among the callers of a cache key.
var tokenFlights flight.Group

func sharedAccessManagerToken(ctx context.Context, cacheKey string, accessMgr AccessManager, httpClient *http.Client) (string, error) {
	token, _, err := tokenFlights.Do(ctx, cacheKey, accessManagerTokenRequestTimeout, func(ctx context.Context) (string, error) {
		// A caller can miss the cache just before the previous flight fills it.
		if token, ok := loadCachedToken(cacheKey); ok {
			return token, nil
		}

		resp, err := requestAccessManagerToken(ctx, accessMgr, httpClient)
		if err != nil {
			return "", err
		}

		storeCachedToken(cacheKey, resp)

		return resp.AccessToken, nil
	})

	return token, err
}
