// Package entities provides the service interfaces for interacting with the
// Midaz API resources — organizations, ledgers, accounts, assets, balances,
// portfolios, segments, transactions, and CRM resources (holders, instruments).
//
// The package entry point is [Entity], constructed via [NewEntityWithConfig]
// (or [NewEntityWithConfigContext] for explicit context propagation). Ledger
// services are reached through the version group that serves them
// (Entity.V1.Accounts, Entity.V2.Holders — see [V1Services] and [V2Services]);
// Tracer services stay flat on Entity (Entity.Rules, Entity.Limits). Each
// accessor is a concrete facade, so callers who want to mock the SDK declare
// the narrow interface they actually call and let the facade satisfy it
// structurally.
//
// All HTTP traffic flows through a shared [HTTPClient] that handles auth
// injection, retries, idempotency keys, and observability hooks. Service
// implementations share a small embedded helper (serviceEntity) so that
// per-service files stay focused on per-service business logic.
package entities

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strings"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/reflectutil"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/auth"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/observability"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/retry"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/security"
)

// Config is an interface for accessing configuration values.
// This allows us to use the config package without creating a direct dependency.
type Config interface {
	// GetHTTPClient returns the HTTP client to use for requests.
	GetHTTPClient() *http.Client

	// GetBaseURLs returns the map of service names to base URLs.
	GetBaseURLs() map[string]string

	// GetObservabilityProvider returns the observability provider.
	GetObservabilityProvider() observability.Provider

	// GetPluginAuth returns the plugin authentication configuration.
	GetPluginAuth() auth.AccessManager
}

// insecureHTTPConfig is an OPTIONAL extension of [Config] that exposes
// the data-plane insecure-HTTP opt-in. The entities layer uses a type
// assertion against this interface so adding the method to [Config] does
// not silently break callers that supply their own Config implementation
// (e.g. test fixtures). When the assertion fails, the SDK defaults to
// strict mode (no insecure HTTP), which matches the v3 default behavior.
type insecureHTTPConfig interface {
	GetAllowInsecureHTTP() bool
}

// configAllowsInsecureHTTP reads the optional insecure-HTTP flag from a
// Config implementation. Returns false for nil or for implementations
// that do not satisfy [insecureHTTPConfig], preserving the strict default.
func configAllowsInsecureHTTP(config Config) bool {
	if ext, ok := config.(insecureHTTPConfig); ok {
		return ext.GetAllowInsecureHTTP()
	}

	return false
}

// tracerAPIKeyConfig is an OPTIONAL extension of [Config] exposing the Tracer
// plane's X-API-Key. Read via a type assertion (same pattern as
// [insecureHTTPConfig]) so test-fixture Config implementations that predate
// the two-plane remodel keep compiling; a missing method means "no API key",
// i.e. the Tracer shares the Ledger Bearer.
type tracerAPIKeyConfig interface {
	GetTracerAPIKey() string
}

// configTracerAPIKey reads the optional Tracer X-API-Key from a Config
// implementation. Empty for nil or for implementations that do not satisfy
// [tracerAPIKeyConfig].
func configTracerAPIKey(config Config) string {
	if ext, ok := config.(tracerAPIKeyConfig); ok {
		return ext.GetTracerAPIKey()
	}

	return ""
}

// actorTokenSourceConfig is an OPTIONAL extension of [Config] exposing the
// actor relay source. Read via a type assertion (same pattern as
// [tracerAPIKeyConfig]) so no method is added to [Config]; a missing method
// means the relay is off.
type actorTokenSourceConfig interface {
	GetActorTokenSource() func(ctx context.Context) (string, bool)
}

// configActorTokenSource reads the optional actor relay source from a Config
// implementation. Nil for nil or for implementations that do not satisfy
// [actorTokenSourceConfig].
func configActorTokenSource(config Config) func(ctx context.Context) (string, bool) {
	if ext, ok := config.(actorTokenSourceConfig); ok {
		return ext.GetActorTokenSource()
	}

	return nil
}

// enableIdempotencyConfig is an OPTIONAL extension of [Config] exposing whether
// automatic idempotency-key generation is enabled. Read via a type assertion
// (same pattern as [tracerAPIKeyConfig]); a Config that does not satisfy it is
// treated as DISABLED, matching DefaultEnableIdempotency (false).
type enableIdempotencyConfig interface {
	GetEnableIdempotency() bool
}

// configEnableIdempotency reads the optional idempotency gate from a Config
// implementation, defaulting to false (disabled) when the method is absent.
func configEnableIdempotency(config Config) bool {
	if ext, ok := config.(enableIdempotencyConfig); ok {
		return ext.GetEnableIdempotency()
	}

	return false
}

// planeRetryConfig is an OPTIONAL extension of [Config] carrying the effective
// retry policy for the plane money-path, resolved ONCE by the caller
// (midaz.Client) so the plane retry round tripper and the legacy *HTTPClient
// agree on the effective values. It exists because the caller's retry option
// chain and custom policy live on the midaz.Client — assembled AFTER Entity
// construction — and are not reachable through the base [Config] methods. Read
// via a type assertion (same pattern as [tracerAPIKeyConfig]); a Config that
// does not satisfy it falls back to retry.DefaultOptions() + nil policy.
type planeRetryConfig interface {
	GetPlaneRetryOptions() *retry.Options
	GetPlaneCustomRetryPolicy() func(*http.Response, error) bool
}

// configPlaneRetry reads the optional plane retry policy from a Config
// implementation. Returns retry.DefaultOptions() + nil policy for nil or for
// implementations that do not satisfy [planeRetryConfig], or when the exposed
// options are nil.
func configPlaneRetry(config Config) (retry.Options, func(*http.Response, error) bool) {
	ext, ok := config.(planeRetryConfig)
	if !ok {
		return *retry.DefaultOptions(), nil
	}

	opts := ext.GetPlaneRetryOptions()
	if opts == nil {
		return *retry.DefaultOptions(), nil
	}

	//nolint:bodyclose // returns a retry-policy func (which has *http.Response in its signature), not an HTTP response.
	return *opts, ext.GetPlaneCustomRetryPolicy()
}

// Entity provides a centralized access point to all entity types in the Midaz SDK.
// It acts as a factory for creating specific entity interfaces for different resource types
// and operations.
type Entity struct {
	// httpClient no longer serves any resource — every accessor routes over a
	// plane client. It survives because [Entity.GetEntityHTTPClient] hands it to
	// callers for debug/user-agent/retry tuning.
	httpClient *HTTPClient

	// planes holds the two generated, typed plane clients (Ledger + Tracer).
	// They are the low-level surface every facade is built on. Nil only when
	// construction never reached the plane-client build step.
	planes *PlaneClients

	// Observability provider for tracing, metrics, and logging
	observability observability.Provider

	// enableIdempotency gates auto-generated X-Idempotency keys on the wired
	// plane write-facades (parity with the legacy SetEnableIdempotency gate).
	// Resolved once at construction from the Config; threaded into each write
	// facade's constructor by initServices.
	enableIdempotency bool

	// Ledger-plane accessors, grouped by the server version that serves them.
	// Midaz keeps both surfaces alive and does not mirror every resource across
	// them, so the group a resource lives in is a fact about the server, not a
	// preference — see [V1Services] and [V2Services]. Reached as client.V1.X /
	// client.V2.X (promoted through the embedded *Entity).
	//
	// These are struct VALUES, not pointers, and deliberately so: a hand-rolled
	// zero-value &Entity{} is legal (Entity and InitServices are both exported),
	// and with a value group its members are simply nil there — exactly as the
	// flat accessors used to be. A pointer group would make the idiomatic guard
	// `if e != nil && e.V1.Accounts != nil` panic on that same zero value, one
	// level deeper than the caller's nil check can see.
	V1 V1Services
	V2 V2Services

	// Tracer-plane accessors. NOT version-grouped: the Tracer serves one surface
	// and carries its version in the base URL rather than in each path, so these
	// stay flat. Nil when the Entity was built without plane clients.
	Rules       *rulesFacade
	Limits      *limitsFacade
	Bindings    *bindingsFacade
	Validations *validationsFacade

	// Policies groups rules and limits into revisions that evaluation reads
	// (Midaz 4.7.0 and later).
	Policies *policiesFacade

	// ApprovalSettings and ChangeRequests read which configuration resources are
	// under four eyes and the writes waiting for another person. Reads only: the
	// acts of turning a setting off and deciding a request are a person's.
	ApprovalSettings *approvalSettingsFacade
	ChangeRequests   *changeRequestsFacade

	// ReviewHolds reads and changes on which rails a REVIEW waits for a person
	// (Tracer plane).
	ReviewHolds *reviewHoldsFacade

	// Reservations is the two-phase reservation facade (reserve, confirm and
	// release, by id or by transaction).
	//
	// Deprecated: the Tracer removed the reservation HTTP routes in 4.2.0, so
	// against a Tracer from 4.2.0 on every call returns the server's 404 as
	// *errors.Error. It is kept unchanged for Tracers before 4.2.0 and is planned
	// for removal in the 7.0 major. To read the holds a validation placed, use
	// Validations.ListReservations.
	Reservations *reservationsFacade

	AuditEvents *auditEventsFacade

	// TracerDashboards reads the Tracer dashboards: the validation metrics of a
	// window, the daily validation series, the rules that matched most and the
	// flagged traffic per payment scheme. Reads only; the server answers with
	// Cache-Control max-age=60.
	TracerDashboards *tracerDashboardsFacade
}

// NewEntityWithConfig creates a new Entity using a Config object.
// This is a convenience constructor that integrates with the config package.
//
// Parameters:
//   - config: A configuration object from the config package. Must have
//     auth (Access Manager) and service URLs properly configured.
//
// Returns:
//   - *Entity: A pointer to the newly created Entity.
//   - error: An error if initialization fails.
//
// Post-construction tuning is exposed via dedicated setters:
//   - (*Entity).SetHTTPClient — replace the underlying *http.Client
//   - (*Entity).SetObservability — install / replace the observability provider
//   - (*HTTPClient).SetDebug — flip the debug-log flag
//   - (*HTTPClient).SetUserAgent — override the User-Agent header
//   - (*HTTPClient).SetLogger / SetSlowCallThreshold — observability tuning
func NewEntityWithConfig(config Config) (*Entity, error) {
	return NewEntityWithConfigContext(context.Background(), config)
}

// NewEntityWithConfigContext creates a new Entity using config and uses ctx for
// construction-time I/O such as the initial Access Manager token exchange.
func NewEntityWithConfigContext(ctx context.Context, config Config) (*Entity, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	if config == nil || reflectutil.IsTypedNil(config) {
		return nil, errors.New("config cannot be nil")
	}

	// Check if plugin auth is enabled
	var authToken string

	pluginAuth := config.GetPluginAuth()

	// With a credential source the credential is per request, so there is
	// nothing to exchange at construction.
	if pluginAuth.Enabled && pluginAuth.CredentialSource == nil {
		// Get a token from the plugin auth service
		provider := func(ctx context.Context) (string, error) {
			return auth.GetTokenFromAccessManager(ctx, pluginAuth, config.GetHTTPClient())
		}

		token, err := provider(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to get token from plugin auth service: %w", auth.WrapAccessManagerTokenFetchError(err))
		}
		// Use the token from the plugin auth service
		authToken = token
	}

	// Create a new entity with the provided configuration
	allowInsecureHTTP := configAllowsInsecureHTTP(config)
	httpClient := NewHTTPClient(config.GetHTTPClient(), authToken, config.GetObservabilityProvider())
	httpClient.SetAllowInsecureHTTP(allowInsecureHTTP)

	normalizedBaseURLs, err := normalizeBaseURLs(config.GetBaseURLs(), allowInsecureHTTP)
	if err != nil {
		return nil, err
	}

	entity := &Entity{
		httpClient:        httpClient,
		observability:     config.GetObservabilityProvider(),
		enableIdempotency: configEnableIdempotency(config),
	}
	planes, err := buildPlaneClients(config, pluginAuth, normalizedBaseURLs)
	if err != nil {
		return nil, err
	}

	entity.planes = planes

	// Initialize service interfaces
	entity.initServices()

	return entity, nil
}

// initServices initializes the service accessors for the entity.
//
// Every accessor is a facade over one of the two generated plane clients. The
// entity's own [*HTTPClient] no longer serves any resource; it survives as the
// object [Entity.GetEntityHTTPClient] hands back for debug/user-agent/retry
// tuning.
func (e *Entity) initServices() {
	if e == nil || e.httpClient == nil {
		return
	}

	if e.httpClient.client == nil {
		e.httpClient.client = defaultHTTPClient()
	}

	// Plane-native facades: every accessor routes over the typed plane clients.
	// The e.planes != nil guard is
	// defensive: no first-party constructor reaches this with planes == nil
	// (buildPlaneClients either errors or returns a non-nil PlaneClients, and
	// NewEntityWithConfigContext always assigns e.planes before initServices).
	// It exists only so a hand-rolled zero-value &Entity{} — legal because
	// Entity and InitServices are exported — cannot nil-deref the plane clients.
	if e.planes != nil {
		e.V1 = newV1Services(e.planes.Ledger, e.enableIdempotency)
		e.V2 = newV2Services(e.planes.Ledger, e.enableIdempotency)

		e.Rules = newRulesFacade(e.planes.Tracer, e.enableIdempotency)
		e.Limits = newLimitsFacade(e.planes.Tracer, e.enableIdempotency)
		e.Policies = newPoliciesFacade(e.planes.Tracer, e.enableIdempotency)
		e.Bindings = newBindingsFacade(e.planes.Tracer, e.enableIdempotency)
		e.ApprovalSettings = newApprovalSettingsFacade(e.planes.Tracer)
		e.ChangeRequests = newChangeRequestsFacade(e.planes.Tracer)
		e.ReviewHolds = newReviewHoldsFacade(e.planes.Tracer)
		e.Validations = newValidationsFacade(e.planes.Tracer)
		e.Reservations = newReservationsFacade(e.planes.Tracer)
		e.AuditEvents = newAuditEventsFacade(e.planes.Tracer)
		e.TracerDashboards = newTracerDashboardsFacade(e.planes.Tracer)
	}
}

// InitServices initializes the service interfaces for the entity.
// This is an exported version of initServices required for the plugin auth interface.
func (e *Entity) InitServices() {
	if e == nil {
		return
	}

	e.initServices()
}

// RefreshHTTPConfiguration is a no-op kept for source compatibility.
//
// In v3 every service entity shares the parent Entity's *HTTPClient, so
// SetDebug / SetUserAgent / SetLogger / SetSlowCallThreshold / WithRetryOptions
// / SetCustomRetryPolicy / SetEnableIdempotency made on
// [Entity.GetEntityHTTPClient] take effect on the next request from any
// service immediately. There is no per-service snapshot to refresh.
//
// Deprecated: this method has no observable effect since the per-service
// HTTPClient consolidation. Calls can be removed without behavior change.
func (e *Entity) RefreshHTTPConfiguration() {
	// No-op: per-service HTTPClient state was eliminated. The parent
	// HTTPClient IS the per-service HTTPClient — Set* mutations propagate
	// naturally because there is exactly one instance.
	_ = e
}

// GetEntityHTTPClient returns the custom HTTP client used by the entity.
// This allows for configuration of the HTTP client after the entity is created.
//
// Returns:
//   - *HTTPClient: The HTTP client used by the entity for API requests.
func (e *Entity) GetEntityHTTPClient() *HTTPClient {
	if e == nil {
		return nil
	}

	return e.httpClient
}

// GetHTTPClient returns the standard HTTP client used by the entity.
// This is required for the plugin auth interface.
//
// Returns:
//   - *http.Client: The standard HTTP client used by the entity for API requests.
func (e *Entity) GetHTTPClient() *http.Client {
	if e == nil || e.httpClient == nil {
		return nil
	}

	return e.httpClient.client
}

// GetObservabilityProvider returns the observability provider used by the entity.
//
// Returns:
//   - observability.Provider: The observability provider used by the entity.
func (e *Entity) GetObservabilityProvider() observability.Provider {
	if e == nil {
		return nil
	}

	return e.observability
}

// SetHTTPClient swaps the *HTTPClient the entity hands back from
// [Entity.GetEntityHTTPClient], preserving the auth token and the rest of the
// client configuration across the swap.
//
// It changes NO API traffic. Every accessor routes over the two generated plane
// clients, whose transport is fixed when they are constructed and is not
// rebuilt here — the pair of services this method used to re-transport is gone.
// To control the transport an actual request uses, pass
// config.WithHTTPClient(client) at construction rather than swapping afterward.
//
// Parameters:
//   - client: The HTTP client to install on the entity's *HTTPClient.
func (e *Entity) SetHTTPClient(client *http.Client) {
	if e == nil {
		return
	}

	if client == nil {
		return
	}

	if e.httpClient == nil {
		e.httpClient = NewHTTPClient(client, "", e.observability)
		e.initServices()

		return
	}

	savedConfig := e.httpClient.cloneConfiguration()

	// Create a new HTTP client with the same auth token and observability
	e.httpClient = NewHTTPClient(client, e.httpClient.authToken, e.observability)
	e.httpClient.applyConfigurationSnapshot(savedConfig)

	// Re-initialize services with the new HTTP client
	e.initServices()
}

// SetObservability installs an observability provider on the entity and its
// underlying HTTPClient.
//
// When the provider reports IsEnabled() == true, a fresh
// observability.MetricsCollector is constructed (see observability.NewMetricsCollector)
// and attached atomically alongside the provider, so observers never see
// a new provider with the previous metrics collector or vice versa.
//
// A nil provider is a no-op.
//
// Returns an error only if the metrics collector fails to initialize.
//
// Parameters:
//   - provider: The observability.Provider to install.
//
// Returns:
//   - error: Non-nil only if MetricsCollector construction fails.
func (e *Entity) SetObservability(provider observability.Provider) error {
	if e == nil {
		return errors.New("entity cannot be nil")
	}

	if e.httpClient == nil {
		return errors.New("entity HTTP client cannot be nil")
	}

	if provider == nil || reflectutil.IsTypedNil(provider) {
		return errors.New("observability provider cannot be nil")
	}

	var metrics *observability.MetricsCollector

	if provider.IsEnabled() {
		collector, err := observability.NewMetricsCollector(provider)
		if err != nil {
			return err
		}

		metrics = collector
	}

	e.httpClient.setObservabilityLocked(provider, metrics)
	e.observability = provider

	return nil
}

func normalizeBaseURLs(baseURLs map[string]string, allowInsecureHTTP bool) (map[string]string, error) {
	normalized := maps.Clone(baseURLs)
	if normalized == nil {
		return nil, errors.New("service URLs map cannot be nil")
	}

	onboarding := strings.TrimSpace(normalized["onboarding"])
	if onboarding == "" {
		return nil, errors.New("missing onboarding URL in service URLs map")
	}

	// The Tracer fallback must happen BEFORE normalization so the loop below can
	// stamp the plane's "/v1" onto a URL inherited from the (now bare) Ledger base.
	if strings.TrimSpace(normalized["tracer"]) == "" {
		normalized["tracer"] = onboarding
	}

	for service, serviceURL := range normalized {
		normalizedURL, err := normalizeServiceURL(serviceURL, planeVersionPath(service), allowInsecureHTTP)
		if err != nil {
			return nil, fmt.Errorf("invalid %s URL: %w", service, err)
		}

		normalized[service] = normalizedURL
	}

	return normalized, nil
}

// planeVersionPath returns the version segment a plane's base URL must carry.
//
// The two planes version themselves differently, and the difference is fixed by
// each plane's OpenAPI contract, not by preference:
//
//   - Ledger (onboarding): its spec declares servers:[{url: "/"}]
//     and carries the version inside every path ("/v1/organizations",
//     "/v2/organizations"). A base-URL pin here would produce "/v1/v1/...".
//   - Tracer: its spec declares servers:[{url: "/v1"}] with unversioned paths
//     ("/validations", "/limits"); the server mounts Huma on a Fiber "/v1" group.
//     The version therefore has to live in the base URL.
func planeVersionPath(service string) string {
	if service == "tracer" {
		return tracerAPIVersionPath
	}

	return ""
}

// normalizeServiceURL validates a plane base URL and stamps versionPath onto it.
//
// An empty versionPath marks the Ledger plane, whose base URL must be BARE: the
// version lives inside every operation path there. A caller-supplied version
// suffix is REJECTED rather than silently accepted — see
// [rejectLedgerVersionSuffix] for why silence is the dangerous option.
func normalizeServiceURL(rawURL, versionPath string, allowInsecureHTTP bool) (string, error) {
	parsedURL, err := url.Parse(strings.TrimRight(strings.TrimSpace(rawURL), "/"))
	if err != nil {
		return "", err
	}

	if parsedURL.Scheme == "" || parsedURL.Host == "" {
		return "", errors.New("URL must include scheme and host")
	}

	if parsedURL.User != nil {
		return "", errors.New("URL must not include user information")
	}

	if parsedURL.RawQuery != "" || parsedURL.Fragment != "" {
		return "", errors.New("URL must not include query parameters or fragments")
	}

	if err := security.ValidateOutboundRequestWithInsecureHTTP(&http.Request{URL: parsedURL}, allowInsecureHTTP); err != nil {
		return "", err
	}

	cleanPath := strings.TrimRight(parsedURL.Path, "/")

	if versionPath == "" {
		if err := rejectLedgerVersionSuffix(cleanPath); err != nil {
			return "", err
		}
	}

	switch {
	case versionPath == "":
		parsedURL.Path = cleanPath
	case cleanPath == "":
		parsedURL.Path = versionPath
	case strings.HasSuffix(cleanPath, versionPath):
		parsedURL.Path = cleanPath
	default:
		parsedURL.Path = cleanPath + versionPath
	}

	return parsedURL.String(), nil
}

// rejectLedgerVersionSuffix refuses a Ledger base URL that ends in a version
// segment.
//
// The SDK used to pin the version onto the base URL, so deployments configured
// MIDAZ_LEDGER_URL=https://host:3002/v1 and .env files in the wild still carry
// that shape. The SDK now versions each operation path itself, so accepting the
// suffix would produce "/v1/v1/organizations/..." — a 404 on every single call,
// with nothing in the error to point at the base URL as the cause. Failing at
// construction time, naming the variable to edit, is the only outcome that tells
// the operator what is actually wrong.
func rejectLedgerVersionSuffix(cleanPath string) error {
	for _, version := range []string{"/v1", "/v2"} {
		if strings.HasSuffix(cleanPath, version) {
			return fmt.Errorf(
				"base URL must not end in %q: the SDK versions Ledger paths itself, so a version suffix here sends every request to %q. Remove it from MIDAZ_LEDGER_URL / MIDAZ_BASE_URL / WithBaseURL / WithLedgerURL",
				version, version+version,
			)
		}
	}

	return nil
}
