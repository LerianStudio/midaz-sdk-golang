package midaz

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/reflectutil"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/observability"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/retry"
)

// markConfigMutated records that a config-mutating option has run. WithConfig
// inspects this flag to refuse a mid-chain replacement that would silently
// void earlier mutations — see WithConfig godoc.
func (c *Client) markConfigMutated() {
	c.configMutated = true
}

// WithBaseURL sets the base URL for API requests.
// Two-layer surface: this is the user-facing wrapper. It delegates to
// [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.WithBaseURL], which most
// callers should not invoke directly. Prefer this option when constructing the
// client via [New].
//
// Parameters:
//   - baseURL: The base URL for API requests (e.g. "https://api.midaz.io").
//
// Returns:
//   - Option: A function that sets the base URL on the Client
//
// See also:
//   - [WithEnvironment] — preferred for production stacks.
//   - [WithLedgerURL], [WithTracerURL] — per-plane overrides.
func WithBaseURL(baseURL string) Option {
	return func(c *Client) error {
		// Validate URL
		_, err := url.Parse(baseURL)
		if err != nil {
			return fmt.Errorf("invalid base URL: %w", err)
		}

		c.markConfigMutated()
		// Apply to config
		return config.WithBaseURL(baseURL)(c.config)
	}
}

// WithTimeout sets the request timeout for API requests.
// Two-layer surface: this is the user-facing wrapper. It delegates to
// [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.WithTimeout], which most
// callers should not invoke directly. Prefer this option when constructing the
// client via [New].
//
// Parameters:
//   - timeout: The timeout duration for requests.
//
// Returns:
//   - Option: A function that sets the timeout on the Client
func WithTimeout(timeout time.Duration) Option {
	return func(c *Client) error {
		c.markConfigMutated()
		// Apply to config
		return config.WithTimeout(timeout)(c.config)
	}
}

// WithUserAgent sets the user agent for API requests.
// Two-layer surface: this is the user-facing wrapper. It delegates to
// [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.WithUserAgent], which most
// callers should not invoke directly. Prefer this option when constructing the
// client via [New].
func WithUserAgent(userAgent string) Option {
	return func(c *Client) error {
		c.markConfigMutated()
		return config.WithUserAgent(userAgent)(c.config)
	}
}

// WithRetryOptions threads pkg/retry tuning knobs onto the entity HTTPClient
// after construction. Use this to override the defaults seeded from
// [pkg/config.WithMaxRetries] / [pkg/config.WithRetryWaitMin] /
// [pkg/config.WithRetryWaitMax], or to set knobs that have no Config
// counterpart (BackoffFactor, JitterFactor, RetryableErrors, RetryableHTTPCodes).
//
// Semantics: override-on-conflict. Config-derived knobs (MaxRetries,
// InitialDelay=RetryWaitMin, MaxDelay=RetryWaitMax) are applied first during
// [setupEntity]; any retry.Option passed here runs afterward and the last
// write wins. Equivalently, the chain is:
//
//	retry.WithMaxRetries(c.config.MaxRetries),     // from Config
//	retry.WithInitialDelay(c.config.RetryWaitMin), // from Config
//	retry.WithMaxDelay(c.config.RetryWaitMax),     // from Config
//	opts...,                                       // user-supplied here
//
// [WithoutRetries] is implemented as a sugar that prepends
// retry.WithMaxRetries(0); pass WithRetryOptions(retry.WithMaxRetries(N))
// after WithoutRetries to re-enable.
//
// Example:
//
//	client, _ := midaz.New(
//	    midaz.WithEnvironment(midaz.EnvironmentLocal),
//	    midaz.WithRetryOptions(
//	        retry.WithMaxRetries(5),
//	        retry.WithJitterFactor(0.4),
//	        retry.WithRetryableHTTPCodes([]int{408, 425, 429, 500, 502, 503, 504}),
//	    ),
//	)
//
// Or use a preset:
//
//	midaz.WithRetryOptions(retry.WithHighReliability())
//
// Returns:
//   - Option: A function that appends the retry options to the Client's pending chain
//
// See also:
//   - [WithCustomRetryPolicy] — replace the policy with an arbitrary predicate.
//   - [WithoutRetries] — disable retries for this client.
//   - [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/retry] — option catalog.
//   - examples/07-retries — runnable demo.
func WithRetryOptions(opts ...retry.Option) Option {
	return func(c *Client) error {
		if err := validateRetryOptions(opts...); err != nil {
			return err
		}

		c.retryOpts = append(c.retryOpts, opts...)
		return nil
	}
}

func validateRetryOptions(opts ...retry.Option) error {
	retryOpts := retry.DefaultOptions()
	for i, opt := range opts {
		if opt == nil {
			return fmt.Errorf("retry option at index %d cannot be nil", i)
		}

		if err := opt(retryOpts); err != nil {
			return fmt.Errorf("retry option at index %d failed: %w", i, err)
		}
	}

	return nil
}

// WithCustomRetryPolicy sets a custom retry policy for the client.
// This allows for more fine-grained control over when to retry requests.
//
// The policy is SUBSTITUTIVE, not additive: once set, it fully decides
// retryability on a failed response (status >= 400) or a transport error, and
// the default retryable-status set is IGNORED. Returning false suppresses the
// retry even for a status the default policy would retry (e.g. a 503) — the
// intended "don't replay, I can't tell if the write landed" escape hatch. A
// 2xx is never passed to the policy and is never retried.
//
// The policy cannot retry a write (POST, PUT, PATCH, DELETE) whose 5xx carries
// the X-Idempotency-Fenced header, whatever its value: the server says the write
// may have landed, so the ledger and Tracer plane clients stop retrying and hand
// that response back, before the policy is asked.
//
// When the token refresh that follows a 401 fails transiently (the Access
// Manager answers 408, 425, 429, 500, 502, 503 or 504, or does not answer), the
// policy receives (nil, err) with the *auth.AccessManagerTokenRequestError in
// the error chain. When the refresh is refused for good, it receives the 401
// response as before.
// When the deadline or cancellation of the request's own context ends while it
// waits for the refresh, the policy receives (nil, context error) without the
// token type. A policy that returns true does not make the engine repeat an
// error with context.Canceled or context.DeadlineExceeded in its chain: the
// engine rejects those, and stops once the request's context has ended.
//
// Layer note: on the two-plane path the policy runs at the transport layer,
// BELOW the facade's error parsing. So the error argument carries only the HTTP
// status (via a StatusCode() int method) on a >=400 response, or the raw
// transport error — not the fully parsed *pkg/errors.Error the legacy
// per-service path passes. Key your policy off the *http.Response (available on
// both paths) rather than the error's concrete type.
//
// Parameters:
//   - shouldRetry: A function that decides whether to retry a request based on response and error
//
// Returns:
//   - Option: A function that sets the retry policy on the Client
//
// See also:
//   - [WithRetryOptions] — tune the default policy without replacing it.
//   - [WithoutRetries] — disable retries entirely.
//   - examples/07-retries — runnable demo.
func WithCustomRetryPolicy(shouldRetry func(*http.Response, error) bool) Option {
	return func(c *Client) error {
		c.customRetryPolicy = shouldRetry

		if c.Entity != nil {
			httpClient := c.GetEntityHTTPClient()
			if httpClient != nil {
				httpClient.SetCustomRetryPolicy(shouldRetry)
			}
		}

		return nil
	}
}

// WithoutRetries is the canonical off-switch for the retry mechanism.
// It pins MaxRetries to 0 on the Config; downstream HTTP calls execute
// exactly once with no automatic retry on transient failures.
//
// Soft-disable semantics: WithoutRetries simply sets MaxRetries=0. A
// subsequent [WithRetryOptions](retry.WithMaxRetries(N)) in the same
// option chain will re-enable retries with N attempts. Last write wins.
// Use this when you want a default-off posture that test code or callers
// can still override.
//
// Use cases:
//   - Tests that must never retry (combine with no override).
//   - Callers that handle their own retry logic at a higher layer.
//
// Returns:
//   - Option: A function that disables retries on the Client
//
// See also:
//   - [WithRetryOptions], [WithCustomRetryPolicy] — alternatives.
//   - examples/07-retries — runnable demo.
func WithoutRetries() Option {
	return func(c *Client) error {
		c.markConfigMutated()
		return config.WithMaxRetries(0)(c.config)
	}
}

// WithObservabilityOptions builds a fresh observability provider from the
// supplied [observability.Option] chain and installs it on the Client. This
// is the canonical entry point for configuring tracing/metrics/logging via
// the OTel-aligned pkg/observability surface.
//
// Replacement semantics: WithObservabilityOptions REPLACES any provider
// previously installed on this Client — including the default disabled
// provider that [New] installs at construction time (see [New] godoc).
// Subsequent WithObservabilityOptions calls likewise replace. There is no
// composition or merge step; the last call wins. To start from a known set
// of defaults, include [observability.WithDevelopmentDefaults] or
// [observability.WithProductionDefaults] as the first item in the chain.
//
// If the resulting provider IsEnabled, a [observability.MetricsCollector] is
// constructed and made available via [Client.GetMetricsCollector]. The
// Client's context is also updated so [observability.WithProvider] is
// reachable on every per-request context derived from [Client.GetContext].
//
// Use this when you need full control over the provider construction:
// custom service name, custom collector endpoint, sample rate, attributes,
// propagators, log level, log output, or component toggles.
//
// Example — full-tracing dev setup with custom collector:
//
//	client, _ := midaz.New(
//	    midaz.WithObservabilityOptions(
//	        observability.WithServiceName("my-service"),
//	        observability.WithEnvironment("development"),
//	        observability.WithCollectorEndpoint("localhost:4317"),
//	        observability.WithComponentEnabled(true, true, true),
//	        observability.WithFullTracingSampling(),
//	    ),
//	)
//
// The environment matters here: a scheme-less endpoint like the one above is
// exported as plaintext, which is refused in the default "production"
// environment. Production deployments pass "https://host:port" instead.
//
// Example — install a known set of dev defaults then tweak one knob:
//
//	midaz.WithObservabilityOptions(
//	    observability.WithDevelopmentDefaults(),
//	    observability.WithServiceName("my-service"),
//	)
//
// For sharing a pre-built provider across multiple clients, prefer
// [WithObservabilityProvider] which skips the construction step.
//
// Parameters:
//   - options: The [observability.Option] chain used to build the provider
//
// Returns:
//   - Option: A function that installs the new provider on the Client
//
// See also:
//   - [WithObservabilityProvider] — pass a pre-built provider.
//   - [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/observability] — option catalog.
//   - examples/10-observability-otel — runnable demo.
func WithObservabilityOptions(options ...observability.Option) Option {
	return func(c *Client) error {
		// Build the provider from the supplied chain. Any previously
		// installed provider (default-disabled from New, or a prior
		// WithObservabilityOptions / WithObservabilityProvider call) is
		// replaced wholesale — see godoc for replacement semantics.
		provider, err := observability.New(c.ctx, options...)
		if err != nil {
			return err
		}

		// The replaced provider is discarded: failing here would orphan the
		// provider just built, so its close error is only reported.
		if c.builtObservability != nil {
			if err := c.builtObservability.Shutdown(c.ctx); err != nil {
				c.Logger().Warn("midaz: closing the replaced observability provider failed", "error", err)
			}
		}

		c.pendingObservability = provider
		c.builtObservability = provider

		if provider.IsEnabled() {
			c.metrics, err = observability.NewMetricsCollector(provider)
			if err != nil {
				return err
			}
		}

		c.ctx = observability.WithProvider(c.ctx, provider)

		return nil
	}
}

// WithObservabilityProvider installs a pre-built [observability.Provider]
// on the Client. Use this when you want to share an observability provider
// across multiple Midaz clients (e.g. one provider, many tenant-scoped
// clients) or when the provider was constructed elsewhere in your
// application's bootstrap.
//
// Two-layer surface: this is the user-facing wrapper. It delegates to
// [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.WithObservabilityProvider],
// which most callers should not invoke directly. Prefer this option when
// constructing the client via [New].
//
// Replacement semantics: WithObservabilityProvider REPLACES any provider
// previously installed on this Client — including the default disabled
// provider that [New] installs at construction time. See [New] godoc.
//
// Ownership: the provider stays the caller's. [Client.Shutdown] never closes
// it, so one provider can serve many clients; shut it down after the last one.
//
// Nil handling: a typed-nil [observability.Provider] (e.g. (*Provider)(nil))
// returns an error; a literal nil interface is treated as a no-op and the
// existing provider is preserved.
//
// Parameters:
//   - provider: The pre-built observability provider to install
//
// Returns:
//   - Option: A function that installs the provider on the Client
//
// See also:
//   - [WithObservabilityOptions] — build a provider inline.
//   - [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/observability.Provider]
//   - examples/10-observability-otel — runnable demo.
func WithObservabilityProvider(provider observability.Provider) Option {
	return func(c *Client) error {
		if provider == nil {
			return nil
		}

		if reflectutil.IsTypedNil(provider) {
			return errors.New("observability provider cannot be nil")
		}

		// Replace any previously installed provider (default-disabled or
		// otherwise). See godoc for replacement semantics.
		c.pendingObservability = provider

		if provider.IsEnabled() {
			var err error

			c.metrics, err = observability.NewMetricsCollector(provider)
			if err != nil {
				return err
			}
		}

		c.ctx = observability.WithProvider(c.ctx, provider)

		return nil
	}
}

// WithEnvironment sets the environment for the client.
// Two-layer surface: this is the user-facing wrapper. It delegates to
// [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.WithEnvironment], which most
// callers should not invoke directly. Prefer this option when constructing the
// client via [New].
//
// This is used for configuration options that vary by environment.
//
// Parameters:
//   - env: The environment to use
//
// Returns:
//   - Option: A function that sets the environment on the Client
//
// See also:
//   - [EnvironmentLocal], [EnvironmentDevelopment], [EnvironmentProduction] — the three values.
//   - [WithBaseURL] — for self-hosted stacks not covered by the standard environments.
func WithEnvironment(env config.Environment) Option {
	return func(c *Client) error {
		c.markConfigMutated()
		// Apply to config
		return config.WithEnvironment(env)(c.config)
	}
}

// WithContext sets the client base context used by client-level helpers and
// observability setup. Entity service methods still use the context passed to
// each service call.
//
// Parameters:
//   - ctx: The context to use
//
// Returns:
//   - Option: A function that sets the context on the Client
func WithContext(ctx context.Context) Option {
	return func(c *Client) error {
		if ctx == nil {
			return errors.New("context cannot be nil")
		}

		c.ctx = ctx

		return nil
	}
}

// WithConfig sets a custom configuration for the client.
// This allows for using a pre-configured Config object instead of individual options.
//
// # Ordering rule
//
// WithConfig replaces the entire client configuration in one shot. If any
// other config-mutating option (WithBaseURL, WithUserAgent, WithEnvironment,
// WithDebug, WithIdempotency, WithErrorBodyExposure, WithoutRetries, …) ran before WithConfig in
// the option chain, those mutations are silently voided by the replacement.
// To prevent that footgun, WithConfig errors loudly when invoked after
// another config-mutating option has already run.
//
// Place WithConfig FIRST in the option chain — or omit per-knob options
// entirely and configure the *config.Config directly before passing it in.
// Per-knob options that have NO Config counterpart (WithLogger,
// WithRetryOptions, WithSlowCallThreshold, WithCustomRetryPolicy, …) can
// freely run on either side of WithConfig because they don't touch
// c.config.
//
// Parameters:
//   - cfg: The configuration to use
//
// Returns:
//   - Option: A function that sets the configuration on the Client
func WithConfig(cfg *config.Config) Option {
	return func(c *Client) error {
		if cfg == nil {
			return errors.New("config cannot be nil")
		}

		if c.configMutated {
			return errors.New("WithConfig must come before any other config-mutating option (WithBaseURL, WithUserAgent, WithEnvironment, WithDebug, WithIdempotency, WithErrorBodyExposure, WithoutRetries, and other config-mutating options …) — placing it later silently voids those mutations")
		}

		c.config = cfg.Clone()
		c.markConfigMutated()

		if provider := c.config.GetObservabilityProvider(); provider != nil && !reflectutil.IsTypedNil(provider) {
			c.pendingObservability = provider
			c.ctx = observability.WithProvider(c.ctx, provider)

			if provider.IsEnabled() {
				metrics, err := observability.NewMetricsCollector(provider)
				if err != nil {
					return err
				}

				c.metrics = metrics
			}
		}

		return nil
	}
}

// WithHTTPClient sets a custom HTTP client for the Client.
// Two-layer surface: this is the user-facing wrapper. It delegates to
// [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.WithHTTPClient], which most
// callers should not invoke directly. Prefer this option when constructing the
// client via [New].
//
// This allows for advanced customization of HTTP client behavior.
//
// Parameters:
//   - client: The HTTP client to use
//
// Returns:
//   - Option: A function that sets the HTTP client on the Client
func WithHTTPClient(client *http.Client) Option {
	return func(c *Client) error {
		c.markConfigMutated()
		return config.WithHTTPClient(client)(c.config)
	}
}

// WithHTTPTransport wraps the transport of the HTTP client every SDK request
// goes through — the Access Manager token exchange and every Ledger and Tracer
// service — without replacing the client.
// Two-layer surface: this is the user-facing wrapper. It delegates to
// [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.WithHTTPTransport],
// which documents the full semantics.
//
// The wrapper receives the transport the SDK would otherwise use (its own pooled
// transport, or the one of the client given to [WithHTTPClient]) and must
// delegate to it. The client's timeout ([WithTimeout]), redirect policy, and the
// SDK's authentication and retry round trippers are kept; the latter two sit
// above the returned round tripper, so it sees every attempt with the
// Authorization header already set. Use it to add per-request headers from the
// request context:
//
//	client, err := midaz.New(
//	    midaz.WithAccessManager(am),
//	    midaz.WithHTTPTransport(func(base http.RoundTripper) http.RoundTripper {
//	        return myHeaderTransport{base: base}
//	    }),
//	)
//
// Parameters:
//   - wrap: Receives the base transport and returns the round tripper to use.
//
// Returns:
//   - Option: A function that installs the wrapper on the Client
func WithHTTPTransport(wrap func(base http.RoundTripper) http.RoundTripper) Option {
	return func(c *Client) error {
		c.markConfigMutated()
		return config.WithHTTPTransport(wrap)(c.config)
	}
}

// WithLedgerURL sets the URL for the Ledger API. The Ledger service serves
// both onboarding and transaction endpoints under the same plane.
//
// Two-layer surface: this is the user-facing wrapper. It delegates to
// [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.WithLedgerURL], which most
// callers should not invoke directly. Prefer this option when constructing the
// client via [New].
//
// This overrides any URL derived from the Environment setting.
//
// Parameters:
//   - ledgerURL: The URL for the Ledger API
//
// Returns:
//   - Option: A function that sets the Ledger URL on the Client
func WithLedgerURL(ledgerURL string) Option {
	return func(c *Client) error {
		c.markConfigMutated()
		return config.WithLedgerURL(ledgerURL)(c.config)
	}
}

// WithTracerURL sets the URL for the Tracer plane — the second of the two
// consolidated server planes (Ledger being the first).
//
// Two-layer surface: this is the user-facing wrapper. It delegates to
// [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.WithTracerURL], which most
// callers should not invoke directly. Prefer this option when constructing the
// client via [New].
//
// This overrides any URL derived from the Environment setting.
//
// Parameters:
//   - tracerURL: The URL for the Tracer plane
//
// Returns:
//   - Option: A function that sets the Tracer URL on the Client
func WithTracerURL(tracerURL string) Option {
	return func(c *Client) error {
		c.markConfigMutated()
		return config.WithTracerURL(tracerURL)(c.config)
	}
}

// WithTracerAPIKey configures the Tracer plane to authenticate with an
// "X-API-Key" header carrying the supplied value, instead of sharing the
// Ledger's Access Manager Bearer token. When absent (the default), the Tracer
// plane reuses the same Bearer token as the Ledger.
//
// Two-layer surface: this is the user-facing wrapper. It delegates to
// [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.WithTracerAPIKey],
// which most callers should not invoke directly.
//
// Parameters:
//   - apiKey: The X-API-Key value for the Tracer plane. Empty is a no-op.
//
// Returns:
//   - Option: A function that sets the Tracer API key on the Client
func WithTracerAPIKey(apiKey string) Option {
	return func(c *Client) error {
		c.markConfigMutated()
		return config.WithTracerAPIKey(apiKey)(c.config)
	}
}

// WithActorRelay makes every request sent through the typed Ledger client carry
// the token of the partner the call is made on behalf of, in the
// X-Lerian-Actor header, so the Ledger applies that partner's rules. It is off
// by default.
//
// Two-layer surface: this is the user-facing wrapper. It delegates to
// [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.WithActorRelay],
// which documents the full semantics.
//
// source is called once per Ledger request with the context of the call. When
// it returns false, or a token that is empty or blank, no header is sent;
// otherwise the trimmed token is set; a [WithHTTPTransport] wrapper runs later
// and a value it sets wins. Retry attempts and the replay after a 401 keep the
// header. source MUST be safe for concurrent use and cheap. The SDK does not
// bound it: it runs in the caller's goroutine before the request is sent, so
// source MUST honor the ctx it receives and MUST NOT block.
//
// Reach: the typed Ledger client only, that is the /v1 and /v2 facades
// (including the default Ledger URL) and the raw Ledger client returned by
// Entity.Planes(). The Tracer plane, the Access Manager token exchange,
// [Client.ServerVersion] and [CRMReader] do not receive the header, whatever
// host each one is served from; a plugin that reads the embedded CRM through
// [CRMReader] gets no partner rules from this option. A nil source makes [New]
// return an error.
//
//	client, err := midaz.New(
//	    midaz.WithAccessManager(am),
//	    midaz.WithActorRelay(actor.TokenFromContext), // func(context.Context) (string, bool)
//	)
//
// Parameters:
//   - source: Returns the partner token for the call's context, and whether one is present.
//
// Returns:
//   - Option: A function that sets the actor token source on the Client
func WithActorRelay(source func(ctx context.Context) (string, bool)) Option {
	return func(c *Client) error {
		c.markConfigMutated()
		return config.WithActorRelay(source)(c.config)
	}
}

// WithDebug enables or disables debug mode.
// Two-layer surface: this is the user-facing wrapper. It delegates to
// [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.WithDebug], which most
// callers should not invoke directly. Prefer this option when constructing the
// client via [New].
//
// In debug mode, the SDK logs detailed information about requests and responses.
//
// Parameters:
//   - enabled: Whether to enable debug mode
//
// Returns:
//   - Option: A function that sets the debug flag on the Client
func WithDebug(enabled bool) Option {
	return func(c *Client) error {
		c.markConfigMutated()
		return config.WithDebug(enabled)(c.config)
	}
}

// WithErrorBodyExposure enables or disables raw upstream error response body
// exposure on SDK errors. When enabled, upstream 4xx/5xx response bodies are
// attached without redaction and only truncated.
func WithErrorBodyExposure(enabled bool) Option {
	return func(c *Client) error {
		c.markConfigMutated()
		return config.WithErrorBodyExposure(enabled)(c.config)
	}
}

// WithIdempotency enables or disables automatic idempotency-key generation
// for unsafe HTTP methods (POST, PUT, PATCH, DELETE). When enabled, the SDK
// attaches an X-Idempotency header derived from a UUID to each unsafe
// request unless [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx.WithIdempotencyKey] was used to set an explicit
// key on the per-request context.
//
// Two-layer surface: this is the user-facing wrapper. It delegates to
// [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.WithIdempotency],
// which most callers should not invoke directly. Prefer this option when
// constructing the client via [New].
//
// Default: disabled (Config.EnableIdempotency = DefaultEnableIdempotency = false):
// a keyless /v1 annotation, block or unblock create sends a key derived from the request
// (the ledger's /v1 slot ignores the action), and the ledger dedupes every other keyless
// transaction create by body. Enable it (or MIDAZ_IDEMPOTENCY=true)
// to send a random key per create, update and delete request.
//
// Exceptions: the V2.AccountPlans writes other than Create never send a key,
// with this option on or with a key in the context. V2.AccountPlans.Create and
// V2.Accounts.CreateBlockExceptions follow this option like the other creates
// but are sent once, as are all V2.AccountPlans writes: Midaz 4.6 serves those
// routes without honoring the key. BillingPackages.Update follows it and is
// sent once too: the ledger ignores the key on that route.
// V2.CustomFieldDefinitions.Create follows this option too and is sent once,
// because the server reads no key on that route; V2.CustomFieldDefinitions.Update
// and V2.CustomFieldDefinitions.Validate send no key, with this option on or with
// a key in the context, and go out once.
//
// The fee families are further exceptions: V2.FeeCharges.Charge always sends a
// key and is refused locally without one (this option supplies a generated
// key, new per call); V2.FeeDebts.Collect sends one only when supplied or
// generated; V2.BillingCharges.Charge, V2.FeeCharges.Cancel and
// V2.BillingCharges.Cancel never send one, with this option on or with a key
// in the context, and are never retried by the retry layer.
//
// Tracer exceptions (Midaz 4.7.0+): policy and binding deletes never send a
// key and go out once. Policy and binding creates, policy publish and revert,
// and rule and limit publish follow this option like the other creates.
//
// Parameters:
//   - enabled: Whether to enable automatic idempotency-key generation
//
// Returns:
//   - Option: A function that sets the idempotency flag on the Client
//
// See also:
//   - [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx.WithIdempotencyKey] — caller-supplied key for one request.
//   - [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx.WithoutAutoIdempotency] — per-call suppression.
//   - examples/06-idempotency — runnable demo.
func WithIdempotency(enabled bool) Option {
	return func(c *Client) error {
		c.markConfigMutated()
		return config.WithIdempotency(enabled)(c.config)
	}
}

// WithAccessManager configures plugin-based authentication via the Lerian
// Access Manager service. The supplied AccessManager must have Address and
// either ClientID and ClientSecret or a CredentialSource; the Enabled field is
// auto-set to true (the act of calling this option is the opt-in).
//
// Two-layer surface: this is the user-facing wrapper. It delegates to
// [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.WithAccessManager],
// which most callers should not invoke directly. Prefer this option when
// constructing the client via [New].
//
// Example:
//
//	c, err := midaz.New(
//	    midaz.WithEnvironment(midaz.EnvironmentProduction),
//	    midaz.WithAccessManager(midaz.AccessManager{
//	        Address:      "https://auth.midaz.io",
//	        ClientID:     "abc",
//	        ClientSecret: os.Getenv("MIDAZ_CLIENT_SECRET"),
//	    }),
//	)
//
// WithAccessManager and [WithAnonymous] are mutually exclusive — applying
// one clears the other (last write wins). v3 requires exactly one auth source
// at construction time; without either, midaz.New() returns a configuration
// error.
//
// See docs/auth.md for the full setup walkthrough.
//
// Parameters:
//   - am: AccessManager configuration. Address is required, plus either
//     ClientID and ClientSecret or CredentialSource; Enabled is auto-populated.
//
// Returns:
//   - Option: a function that wires AccessManager onto the underlying Config.
//
// See also:
//   - [WithAnonymous] — opt out of authentication (local stacks only).
//   - [AccessManager] — the credential bag.
//   - docs/auth.md — authentication setup walkthrough.
//   - examples/02-auth — runnable demo.
func WithAccessManager(am AccessManager) Option {
	return func(c *Client) error {
		c.markConfigMutated()
		return config.WithAccessManager(am)(c.config)
	}
}

// WithAnonymous explicitly opts the client out of authentication. This is
// the only sanctioned way to construct a client without credentials in v3 —
// without WithAnonymous AND without [WithAccessManager], midaz.New()
// returns a typed configuration error of the form
//
//	"no auth source configured; use WithAccessManager or WithAnonymous"
//
// Two-layer surface: this is the user-facing wrapper. It delegates to
// [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.WithAnonymous],
// which most callers should not invoke directly. Prefer this option when
// constructing the client via [New].
//
// Use cases: local development against an unsecured midaz stack, integration
// tests against testcontainers, or read-only inspection where the operator
// has confirmed the target endpoints don't require auth.
//
// WithAnonymous and [WithAccessManager] are mutually exclusive — applying
// one clears the other (last write wins).
//
// Returns:
//   - Option: a function that flags the underlying Config as deliberately
//     auth-less so validation accepts it.
//
// See also:
//   - [WithAccessManager] — production-shape OAuth via Lerian Access Manager.
//   - docs/auth.md — when to use anonymous vs authenticated.
func WithAnonymous() Option {
	return func(c *Client) error {
		c.markConfigMutated()
		return config.WithAnonymous()(c.config)
	}
}

// WithAllowInsecureAccessManagerHTTP opts the client into accepting plain
// http:// Access Manager URLs even for non-loopback hosts. The default is
// strict (HTTPS or loopback only); flipping this true bypasses transport
// security on the credential-bearing token-exchange request.
//
// Two-layer surface: this is the user-facing wrapper. It delegates to
// [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.WithAllowInsecureAccessManagerHTTP],
// which most callers should not invoke directly.
//
// SECURITY: this disables a deliberate construction-time security gate.
// Production deployments must leave this off (the default). The flag
// exists for the canonical in-cluster Kubernetes pattern where the Access
// Manager is reached via a Service DNS name such as
// http://plugin-access-manager-auth.midaz-plugins.svc.cluster.local:4000,
// where the transport is already protected by a service mesh or trusted
// network segment.
//
// When this option is set to true, midaz.New emits a Warn-level log line
// at construction so the override is auditable in deployment logs:
//
//	"Access Manager configured with insecure HTTP. Only valid for trusted
//	 in-cluster networks. Production deployments must use HTTPS."
//
// Equivalent env var: MIDAZ_ACCESS_MANAGER_ALLOW_INSECURE_HTTP=true (consumed
// via [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.FromEnvironment]).
//
// Parameters:
//   - allow: Whether to permit plain http:// for non-loopback Access
//     Manager URLs.
//
// Returns:
//   - Option: A function that wires the flag onto the underlying Config.
//
// See also:
//   - [WithAccessManager] — the auth source this flag relaxes scheme rules for.
func WithAllowInsecureAccessManagerHTTP(allow bool) Option {
	return func(c *Client) error {
		c.markConfigMutated()
		return config.WithAllowInsecureAccessManagerHTTP(allow)(c.config)
	}
}

// WithAllowInsecureHTTP opts the configured Ledger and Tracer plane URLs
// out of the SDK's "http:// only for localhost" gate. DEFAULT IS FALSE
// (strict). Set this for the canonical Kubernetes cluster-internal
// pattern where the SDK reaches midaz-ledger / midaz-tracer via Service DNS
// (e.g. http://midaz-ledger.midaz-mt.svc.cluster.local:3000) over a
// service-mesh-protected network. Also valid for dev/test deployments
// behind a controlled network boundary.
//
// Two-layer surface: this is the user-facing wrapper. It delegates to
// [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.WithAllowInsecureHTTP],
// which most callers should not invoke directly.
//
// SECURITY: this disables a deliberate transport-security gate. Production
// deployments over the public internet must leave this off. The flag
// lifts only the http-non-localhost rule — the scheme allowlist
// (http/https), userinfo rejection, and missing-host rejection remain
// active at both config-time (parseURL) and request-time
// ([pkg/security.ValidateOutboundRequestWithInsecureHTTP]).
//
// ORDERING NOTE: this option mutates a flag read by [WithLedgerURL],
// [WithTracerURL], and [WithBaseURL] when those options run. Apply
// WithAllowInsecureHTTP BEFORE the URL setters in your option chain:
//
//	client, err := midaz.New(
//	    midaz.WithAllowInsecureHTTP(true),
//	    midaz.WithLedgerURL("http://midaz-ledger.midaz-mt.svc.cluster.local:3000"),
//	    midaz.WithAccessManager(am),
//	)
//
// Env-loaded callers (MIDAZ_LEDGER_URL / MIDAZ_TRACER_URL / MIDAZ_BASE_URL via
// FromEnvironment) get the right ordering automatically — FromEnvironment
// loads MIDAZ_ALLOW_INSECURE_HTTP before processing URLs.
//
// Equivalent env var: MIDAZ_ALLOW_INSECURE_HTTP=true (consumed via
// [github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config.FromEnvironment]).
//
// This flag is independent of [WithAllowInsecureAccessManagerHTTP], which
// gates the Access Manager (auth) URL. Set both when both the Access
// Manager and the Ledger live behind the cluster mesh.
//
// Parameters:
//   - allow: Whether to permit plain http:// for non-loopback Ledger/Tracer hosts.
//
// Returns:
//   - Option: A function that wires the flag onto the underlying Config.
//
// See also:
//   - [WithLedgerURL], [WithTracerURL], [WithBaseURL] — URL setters this flag relaxes.
//   - [WithAllowInsecureAccessManagerHTTP] — the auth-plane equivalent.
func WithAllowInsecureHTTP(allow bool) Option {
	return func(c *Client) error {
		c.markConfigMutated()
		return config.WithAllowInsecureHTTP(allow)(c.config)
	}
}

// WithLogger sets the canonical *slog.Logger for the client. Once configured,
// the SDK emits structured log lines for retry attempts, slow calls, and
// internal warnings through this logger.
//
// The SDK is silent by default (discard handler). Pass WithLogger to opt in.
// When both WithLogger and Config.Debug=true (typically via FromEnvironment)
// are present, WithLogger always wins — the MIDAZ_DEBUG bypass that existed
// in v2 is gone in v3.
//
// Integrations (paired with WithAnonymous for brevity in these snippets;
// production setups would supply WithAccessManager):
//
//	// stdlib slog with JSON to stdout
//	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
//	c, _ := midaz.New(midaz.WithLogger(logger), midaz.WithAnonymous())
//
//	// charmbracelet/log
//	import charm "github.com/charmbracelet/log"
//	clog := charm.NewWithOptions(os.Stderr, charm.Options{Level: charm.DebugLevel})
//	c, _ := midaz.New(midaz.WithLogger(slog.New(clog)), midaz.WithAnonymous())
//
//	// zap via slog adapter (Go 1.22+)
//	import "go.uber.org/zap/exp/zapslog"
//	zl, _ := zap.NewProduction()
//	c, _ := midaz.New(
//	    midaz.WithLogger(slog.New(zapslog.NewHandler(zl.Core(), nil))),
//	    midaz.WithAnonymous(),
//	)
//
// Passing nil clears any previously-configured logger and reverts to the
// silent discard default.
//
// Returns:
//   - Option: A function that sets the logger on a Client.
//
// See also:
//   - [WithSlowCallThreshold] — emit a warn-level record for slow calls.
//   - docs/logging.md — logging contract and adapter recipes (zap, zerolog, logrus).
//   - examples/08-logging-slog — runnable demo.
func WithLogger(logger *slog.Logger) Option {
	return func(c *Client) error {
		c.logger = logger
		c.loggerSet = true

		return nil
	}
}

// WithSlowCallThreshold configures the duration above which a successful API
// call triggers a Warn-level structured log line on the configured logger.
// The line includes operation, http.method, url.path, http.status_code,
// duration_ms, and request_id when available.
//
// Zero (default) disables slow-call warnings.
//
// Negative values are coerced to zero (disabled). Setting a positive
// threshold without WithLogger is harmless — the warning lands on the
// discard handler.
//
// Returns:
//   - Option: A function that sets the slow-call threshold on a Client.
func WithSlowCallThreshold(threshold time.Duration) Option {
	return func(c *Client) error {
		if threshold < 0 {
			threshold = 0
		}

		c.slowCallThreshold = threshold

		return nil
	}
}
