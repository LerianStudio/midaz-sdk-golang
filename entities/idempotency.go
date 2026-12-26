// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/gentracer"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
)

// resolveIdempotency computes the X-Idempotency key and X-TTL value for a
// write on the generated transport.
//
// This is a money-path invariant. The generated ledger client does NOT inherit
// the legacy *HTTPClient's ctx→header injection: the auth round tripper only
// PRESERVES headers across a 401 refresh replay, it never creates them. Without
// this helper a create would leave with no idempotency key, so a network retry
// would post a second balance mutation — a double-entry violation. Every write
// facade routes its key/TTL through here so the guarantee holds in one place.
//
// Key precedence (first non-empty wins), mirroring the legacy path:
//  1. explicitKey — a caller-supplied input-struct field (most explicit).
//  2. sdkctx.WithIdempotencyKey(ctx) — request-scoped key.
//  3. auto-generated UUID — only when autoGen is true AND the caller did not
//     opt out via sdkctx.WithoutAutoIdempotency (which never blocks the /v1
//     derived key of /v1 annotation, block and unblock, see resolveV1Create). Creates are unsafe-but-
//     idempotent, so they pass autoGen=true when the client gate is on.
//     Actions like commit/cancel/revert pass autoGen=false — they carry a key
//     only when one is supplied explicitly or via ctx.
//
// ttl comes from sdkctx.WithIdempotencyTTL(ctx); it is "" when unset, in which
// case the caller must omit X-TTL and let the server apply its default (300s).
//
// The caller gates autoGen on the client-level MIDAZ_IDEMPOTENCY flag, which
// defaults to false: a keyless create then carries no random key (a /v1 annotation,
// block or unblock create derives one, see resolveV1Create; the ledger dedupes other transaction, holder and instrument creates by body).
//
// mark is non-nil only for a minted key: the editor that tells the retry layer
// the request carries the SDK's own key for this call (see mintedKeyCtx).
func resolveIdempotency(ctx context.Context, explicitKey string, autoGen bool) (key, ttl string, mark []genledger.RequestEditorFn) {
	ttl, _ = sdkctx.IdempotencyTTLFromContext(ctx)
	ctxKey := sdkctx.IdempotencyKeyFromContext(ctx)

	switch {
	case explicitKey != "":
		return explicitKey, ttl, nil
	case ctxKey != "":
		return ctxKey, ttl, nil
	case autoGen && !sdkctx.AutoIdempotencySuppressed(ctx):
		key = uuid.NewString()

		return key, ttl, []genledger.RequestEditorFn{func(_ context.Context, req *http.Request) error {
			*req = *req.WithContext(context.WithValue(req.Context(), mintedKeyCtx{}, key))

			return nil
		}}
	default:
		return "", ttl, nil
	}
}

// resolveV1Create is resolveIdempotency for a /v1 annotation, block or unblock create. They share one
// body shape and the ledger's /v1 keyless slot ignores the action, so a keyless one derives a key from
// the request; json, inflow and outflow stay keyless (the bare-body slot v6.4.0 used).
// WithoutAutoIdempotency stops only the random key, never this one.
func resolveV1Create(ctx context.Context, explicitKey string, autoGen bool) (key, ttl string, mark []genledger.RequestEditorFn) {
	key, ttl, mark = resolveIdempotency(ctx, explicitKey, autoGen)
	if key == "" {
		mark = []genledger.RequestEditorFn{deriveKeyFromRequest}
	}

	return key, ttl, mark
}

// deriveKeyFromRequest stamps X-Idempotency with the lowercase hex SHA-256 of method, path and body.
func deriveKeyFromRequest(_ context.Context, req *http.Request) error {
	body, err := req.GetBody()
	if err != nil {
		return err
	}

	defer body.Close()

	h := sha256.New()
	prefix := strings.NewReader(req.Method + "\n" + req.URL.Path + "\n")

	if _, err := io.Copy(h, io.MultiReader(prefix, body)); err != nil {
		return err
	}

	key := hex.EncodeToString(h.Sum(nil))
	req.Header.Set(idempotencyHeader, key)
	*req = *req.WithContext(context.WithValue(req.Context(), mintedKeyCtx{}, key))

	return nil
}

// mintedKeyCtx marks on a request's context the X-Idempotency key the SDK minted
// for that call. Unexported, so no caller can set it: the retry layer retries a
// 0084 only when this mark equals the request's key.
type mintedKeyCtx struct{}

// setHeader returns a RequestEditorFn that sets one header on the outbound
// request. It is the header-side sibling of setQueryParam (in
// organizations_facade.go) and carries the X-Idempotency key on generated ops
// that take no params struct (commit/cancel/revert), where a request editor is
// the only injection seam.
func setHeader(key, value string) genledger.RequestEditorFn {
	return func(_ context.Context, req *http.Request) error {
		req.Header.Set(key, value)

		return nil
	}
}

// idempotencyEditors builds the request-editor list that stamps X-Idempotency
// on a wired LEDGER write. autoGen gates ONLY the auto-generated key (parity
// with the legacy ensureIdempotencyHeader gate); an explicit or context key
// (sdkctx.WithIdempotencyKey) still resolves and stamps when autoGen is false.
// Returns nil (header-free) when no key resolves. The stamp is applied when the
// generated client builds the request, so it survives transport-level retries
// (the retry round tripper clones the already-stamped request).
func idempotencyEditors(ctx context.Context, autoGen bool) []genledger.RequestEditorFn {
	key, ttl, mark := resolveIdempotency(ctx, "", autoGen)
	if key == "" {
		return nil
	}

	editors := append([]genledger.RequestEditorFn{setHeader(idempotencyHeader, key)}, mark...)
	if ttl != "" {
		editors = append(editors, setHeader(ttlHeader, ttl))
	}

	return editors
}

// idempotencyEditorsOnce is idempotencyEditors for a write sent once whatever
// its key: it adds an editor that marks the request context with
// sdkctx.WithoutHTTPRetries, so the retry layer (resolveOptions) zeroes its
// retries. It serves the /v2 routes Midaz 4.6 serves without honoring the key
// (account plan create, block exceptions), where a resend could create a
// second write; the billing package update, which no Midaz guards with the
// key, where a resend could undo a newer one; and the custom field definition
// create, whose route reads no key, so a resend of one that landed answers
// 409/0622. The mark rides on the request, like mintedKeyCtx, so the caller's
// context is untouched.
func idempotencyEditorsOnce(ctx context.Context, autoGen bool) []genledger.RequestEditorFn {
	return append(idempotencyEditors(ctx, autoGen), func(_ context.Context, req *http.Request) error {
		*req = *req.WithContext(sdkctx.WithoutHTTPRetries(req.Context()))

		return nil
	})
}

// setHeaderTracer is the gentracer twin of setHeader. The two generated packages
// declare distinct RequestEditorFn named types over the same underlying
// func(context.Context, *http.Request) error, so a tracer op cannot take a
// genledger editor — hence the near-duplicate.
func setHeaderTracer(key, value string) gentracer.RequestEditorFn {
	return func(_ context.Context, req *http.Request) error {
		req.Header.Set(key, value)

		return nil
	}
}

// idempotencyEditorsTracer is the gentracer twin of idempotencyEditors, same
// gate semantics. Tracer writes stamp through it. No key is sent by policy and
// binding deletes, by edits that name a version (idempotencyEditorsTracerEdit),
// or by SetRules and SetLimits.
// On the creates, the rule, limit and policy publishes and the policy revert,
// Midaz 4.7 honors the key: a resend with the same key and body answers the
// first outcome, the same key with another body answers 409/0084, and a 5xx
// carrying X-Idempotency-Fenced is not retried (see retryRoundTripper.attempt).
// A key sent here makes the write eligible for the retry layer. Unlike
// idempotencyEditors it does not mark a minted key, so a 0084 on the Tracer is
// never retried. (Validations and reservations are deliberately NOT stamped;
// they dedup on body identifiers.)
func idempotencyEditorsTracer(ctx context.Context, autoGen bool) []gentracer.RequestEditorFn {
	key, ttl, _ := resolveIdempotency(ctx, "", autoGen)
	if key == "" {
		return nil
	}

	editors := []gentracer.RequestEditorFn{setHeaderTracer(idempotencyHeader, key)}
	if ttl != "" {
		editors = append(editors, setHeaderTracer(ttlHeader, ttl))
	}

	return editors
}

// bodyDedupedCreate matches the ledger creates held under a hash of the body when sent
// without X-Idempotency (transaction, holder and instrument creates); every other
// keyless write is a new write on every attempt.
var bodyDedupedCreate = regexp.MustCompile(`/(v1/organizations/[^/]+/ledgers/[^/]+/transactions/(json|inflow|outflow|annotation|block|unblock)|` +
	`v2/transactions/(direct|hold|block|unblock|batch)|v2/organizations/[^/]+/holders|v2/organizations/[^/]+/holders/[^/]+/instruments)$`)

// ledgerDedupesByBody reports whether a keyless request may be retried because the ledger
// answers its replay with the first outcome instead of running it again.
func ledgerDedupesByBody(req *http.Request) bool {
	return req.Method == http.MethodPost && bodyDedupedCreate.MatchString(req.URL.Path)
}

// idempotencyEditorsTracerEdit is idempotencyEditorsTracer for a rule, limit or
// policy edit. An edit that carries a DraftVersion or a working revision sends no key, so the retry layer
// never resends it: the resend of an edit that already landed would answer 0603
// for a write that happened.
func idempotencyEditorsTracerEdit(ctx context.Context, autoGen bool, base int64) []gentracer.RequestEditorFn {
	if base != 0 {
		return nil
	}

	return idempotencyEditorsTracer(ctx, autoGen)
}
