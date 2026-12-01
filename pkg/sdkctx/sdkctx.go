// Package sdkctx provides per-request context helpers for the Midaz Go SDK.
//
// These helpers attach metadata to a context.Context that the SDK reads at
// request-construction time. They are the per-call counterparts to client-level
// configuration set via midaz.With*.
//
// # Available helpers
//
//   - [WithIdempotencyKey] / [IdempotencyKeyFromContext] — explicit idempotency
//     key for unsafe HTTP requests (POST/PUT/PATCH/DELETE). Takes precedence
//     over auto-generated keys.
//   - [WithIdempotencyTTL] / [IdempotencyTTLFromContext] — idempotency-slot
//     TTL (seconds) emitted as the X-TTL header on the next create; omitted
//     when unset so the server default (300s) applies.
//   - [WithoutAutoIdempotency] / [AutoIdempotencySuppressed] — suppress
//     auto-idempotency for a single call when client-level idempotency is on.
//   - [WithoutHTTPRetries] / [HTTPRetriesSuppressed] — suppress the SDK HTTP
//     retry loop for one call when a higher-level retry owner already exists.
//   - [WithoutTransactionFees] / [TransactionFeesSuppressed] — read a /v2
//     transaction by id without its fee list.
//   - [WithIncludeDeleted] / [IncludeDeletedFromContext] — include soft-deleted
//     resources in Get/List operations.
//   - [WithHardDelete] / [HardDeleteFromContext] — perform a hard delete instead
//     of the default soft delete.
//
// # Design rationale
//
// Per-request context helpers complement (but do not replace) client-level
// configuration. The precedence order for each concern is documented per
// helper. As a general rule: per-request context > client option > env var.
//
// In v2, these helpers lived in the entities package. v3 moved them here as
// part of the convergence pass and the entities.With* shims (the four
// per-request context helpers + the post-construction Options like
// entities.WithDebug/WithUserAgent/WithObservability) have been deleted.
// pkg/sdkctx is the only sanctioned place for per-request context plumbing
// in v3.
package sdkctx

import (
	"context"
	"strconv"
)

// ----- Idempotency key -----

type idempotencyKeyType struct{}

// WithIdempotencyKey attaches an idempotency key to the request context.
// The HTTP client emits it as the X-Idempotency header on the next unsafe
// request. An empty key is a no-op.
//
// Precedence (first non-empty source wins):
//  1. Caller-supplied input field — for service methods whose input struct
//     carries an IdempotencyKey field (e.g.,
//     [github.com/LerianStudio/midaz-sdk-golang/v6/models.CreateTransactionInput]),
//     the input-level value is the most explicit caller assertion and wins
//     over a ctx-supplied key.
//  2. ctx-supplied via WithIdempotencyKey — request-scoped, useful when the
//     input struct lacks the field or when propagating the same key across
//     a chain of calls.
//  3. Auto-generated UUID — applied by the HTTP client when client-level
//     auto-idempotency is enabled (see [WithoutAutoIdempotency] for the
//     per-call opt-out).
//
// See also [IdempotencyKeyFromContext], [WithoutAutoIdempotency].
func WithIdempotencyKey(ctx context.Context, key string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}

	if key == "" {
		return ctx
	}

	return context.WithValue(ctx, idempotencyKeyType{}, key)
}

// IdempotencyKeyFromContext returns the idempotency key previously stored
// via [WithIdempotencyKey], or empty string if none was set.
func IdempotencyKeyFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}

	if v := ctx.Value(idempotencyKeyType{}); v != nil {
		if s, ok := v.(string); ok {
			return s
		}
	}

	return ""
}

// ----- Idempotency slot TTL -----

type idempotencyTTLType struct{}

// WithIdempotencyTTL attaches an idempotency-slot TTL (in seconds) to the
// request context. The HTTP write path emits it as the X-TTL header alongside
// the X-Idempotency key on the next create. A non-positive value is a no-op —
// the header is omitted and the server applies its default (300s).
//
// This is the per-request counterpart to [WithIdempotencyKey]: the key names
// the slot, the TTL bounds how long the server remembers it.
//
// See also [IdempotencyTTLFromContext], [WithIdempotencyKey].
func WithIdempotencyTTL(ctx context.Context, seconds int) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}

	if seconds <= 0 {
		return ctx
	}

	return context.WithValue(ctx, idempotencyTTLType{}, strconv.Itoa(seconds))
}

// IdempotencyTTLFromContext returns the idempotency-slot TTL (seconds, as a
// string) previously stored via [WithIdempotencyTTL], and whether one was set.
// When ok is false the caller must omit X-TTL so the server default applies.
func IdempotencyTTLFromContext(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}

	if v, ok := ctx.Value(idempotencyTTLType{}).(string); ok {
		return v, true
	}

	return "", false
}

// ----- Auto-idempotency suppression -----

type suppressAutoIdempotencyType struct{}

// WithoutAutoIdempotency tags the context so the HTTP client will NOT
// generate a random opt-in idempotency key for the next unsafe request,
// even when client-level auto-idempotency is enabled. The key a /v1
// annotation, block or unblock create derives from the request is still sent: the
// ledger's /v1 keyless slot ignores the action, so those three would otherwise collide.
//
// Use this for the rare call where idempotency is genuinely undesired
// (e.g., fire-and-forget administrative endpoints).
//
// An explicit key set via [WithIdempotencyKey] takes precedence — it is
// honored even when WithoutAutoIdempotency is set, since an explicit
// caller-supplied key always wins.
//
// See also [AutoIdempotencySuppressed], [WithIdempotencyKey].
func WithoutAutoIdempotency(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}

	return context.WithValue(ctx, suppressAutoIdempotencyType{}, true)
}

// AutoIdempotencySuppressed reports whether [WithoutAutoIdempotency] was
// applied to the context.
func AutoIdempotencySuppressed(ctx context.Context) bool {
	if ctx == nil {
		return false
	}

	v, ok := ctx.Value(suppressAutoIdempotencyType{}).(bool)

	return ok && v
}

// ----- HTTP retry suppression -----

type suppressHTTPRetriesType struct{}

// WithoutHTTPRetries tags the context so the entity HTTP client performs only
// one attempt for the next request, even when client-level retries are enabled.
//
// Use this when a higher-level operation owns the retry budget and needs to
// avoid multiplicative retry amplification. The request may still carry an
// explicit idempotency key; this helper only suppresses the transport retry
// loop.
func WithoutHTTPRetries(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}

	return context.WithValue(ctx, suppressHTTPRetriesType{}, true)
}

// HTTPRetriesSuppressed reports whether [WithoutHTTPRetries] was applied to
// the context.
func HTTPRetriesSuppressed(ctx context.Context) bool {
	if ctx == nil {
		return false
	}

	v, ok := ctx.Value(suppressHTTPRetriesType{}).(bool)

	return ok && v
}

// ----- Transaction fee list suppression -----

type suppressTransactionFeesType struct{}

// WithoutTransactionFees tags the context so V2.Transactions.Get reads the
// transaction without its fee list: the request carries include_fees=false and
// the transaction comes back with Fees nil. Untagged, Get sends no query and
// the server includes the list.
//
// Only V2.Transactions.Get reads the tag. Every other call ignores it, the
// creates, the listing and V2.Transactions.GetFees included.
//
// The include_fees query belongs to the Midaz 4.6.0 contract. How a server
// earlier than 4.6.0 answers it was not tested. A 4.6.0 server answers a read
// that carries an unknown query (foo=bar) as it answers one without it.
//
// See also [TransactionFeesSuppressed].
func WithoutTransactionFees(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}

	return context.WithValue(ctx, suppressTransactionFeesType{}, true)
}

// TransactionFeesSuppressed reports whether [WithoutTransactionFees] was
// applied to the context.
func TransactionFeesSuppressed(ctx context.Context) bool {
	if ctx == nil {
		return false
	}

	v, ok := ctx.Value(suppressTransactionFeesType{}).(bool)

	return ok && v
}

// ----- Include deleted -----

type includeDeletedType struct{}

// WithIncludeDeleted tags the context so that Get/List operations include
// soft-deleted resources in the response. The default behavior is to exclude
// them.
//
// This replaces the v2 boolean parameter on Holders.GetHolder and
// Aliases.GetAlias, harmonizing soft-delete handling across all entities.
//
// See also [IncludeDeletedFromContext], [WithHardDelete].
func WithIncludeDeleted(ctx context.Context, include bool) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}

	return context.WithValue(ctx, includeDeletedType{}, include)
}

// IncludeDeletedFromContext reports whether [WithIncludeDeleted] was applied
// to the context with a true value.
func IncludeDeletedFromContext(ctx context.Context) bool {
	if ctx == nil {
		return false
	}

	v, ok := ctx.Value(includeDeletedType{}).(bool)

	return ok && v
}

// ----- Hard delete -----

type hardDeleteType struct{}

// WithHardDelete tags the context so that Delete operations perform a hard
// delete (permanent removal) instead of the default soft delete (marking as
// deleted but preserving the record).
//
// This replaces the v2 boolean parameter on Holders.DeleteHolder and
// Aliases.DeleteAlias, harmonizing delete handling across all entities.
//
// Use with care — hard deletes are non-recoverable.
//
// See also [HardDeleteFromContext], [WithIncludeDeleted].
func WithHardDelete(ctx context.Context, hard bool) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}

	return context.WithValue(ctx, hardDeleteType{}, hard)
}

// HardDeleteFromContext reports whether [WithHardDelete] was applied to the
// context with a true value.
func HardDeleteFromContext(ctx context.Context) bool {
	if ctx == nil {
		return false
	}

	v, ok := ctx.Value(hardDeleteType{}).(bool)

	return ok && v
}
