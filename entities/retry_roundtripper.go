package entities

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/retry"
)

// idempotencyFencedHeader is set by Midaz 4.7 on a write failure after which the
// write may have landed. Its presence, with any value, stops the retry of that
// write (see attempt).
const idempotencyFencedHeader = "X-Idempotency-Fenced"

// idempotencyHeldHeader is "true" when the ledger says an earlier request holds
// the key.
const idempotencyHeldHeader = "X-Idempotency-Held"

// retryRoundTripper is the OUTERMOST transport layer on the two generated plane
// clients (Ledger + Tracer). The composed chain is:
//
//	http.Client.Transport = retryRoundTripper → authRefreshRoundTripper → base
//
// It re-runs a request through the shared pkg/retry engine on retryable HTTP
// statuses (and transport errors the engine classifies as retryable), while
// upholding the money-path no-double-charge invariant:
//
//   - Unsafe methods (POST/PUT/PATCH/DELETE) retry ONLY when an X-Idempotency
//     key is present or the ledger dedupes the create by body
//     (ledgerDedupesByBody). Any other keyless write is tried exactly once — a
//     retried keyless write could be a second balance mutation.
//   - A write whose 5xx carries X-Idempotency-Fenced (any value) is never
//     retried, even under a custom policy: the server says it may have landed.
//   - Every attempt carries the IDENTICAL request headers (idempotency key
//     included) and an identical, freshly-rewound body, so a retry is a
//     byte-for-byte replay of the same operation.
//   - The inner authRefreshRoundTripper owns 401 refresh-and-replay; 401 is
//     deliberately NOT in the retry RT's retryable set.
type retryRoundTripper struct {
	base http.RoundTripper
	opts retry.Options
	// customPolicy, when non-nil, is SUBSTITUTIVE (parity with the legacy
	// *HTTPClient path): on a >=400 response or a transport error it fully
	// decides retryability and the default RetryableHTTPCodes set is ignored;
	// it never sees a 2xx. Because the RT runs below the facade's error-parsing
	// layer it receives a status-only error, not the parsed SDK error. Nil is
	// safe (status-based retry applies).
	customPolicy func(*http.Response, error) bool
}

// newRetryRoundTripper wraps base with the retry layer. base is the inner auth
// round tripper (or, in tests, the raw transport); nil falls back to
// http.DefaultTransport.
func newRetryRoundTripper(base http.RoundTripper, opts retry.Options, customPolicy func(*http.Response, error) bool) *retryRoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}

	return &retryRoundTripper{base: base, opts: opts, customPolicy: customPolicy}
}

// RoundTrip executes req through the retry engine. On a retryable outcome it
// replays the request; on success or a non-retryable outcome it returns the
// response as-is; on exhaustion of a retryable status it returns the final
// (buffered, still-decodable) response with a nil error so the facade parses
// the persistent problem-JSON exactly as it would with no retry.
func (rt *retryRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	effective := rt.resolveOptions(req)

	// lastResp holds the most recent *decodable* response. On a retryable
	// status it is the buffered copy (body preserved); on success or a
	// non-retryable status it is the untouched response. It stays nil for a
	// transport failure, so the exhaustion branch can tell "persistent 5xx"
	// (return the response) from "network down" (return the error).
	var (
		lastResp *http.Response
		lastErr  error
	)

	start, held := time.Now(), slotHeldFor(req)
	pastToken := false

	err := retry.DoWithContext(retry.WithOptionsContext(ctx, &effective), func() error {
		// A write retried after its idempotency slot expired would run again as a new write.
		if lastErr != nil && held > 0 && time.Since(start) >= held {
			return retry.AsNonRetryable(lastErr)
		}

		//nolint:bodyclose // the kept response is either returned to the caller (who closes it), superseded by the next attempt, or already drained+rebuilt by bufferRetryableResponse.
		resp, attemptErr := rt.attempt(ctx, req, effective.RetryableHTTPCodes, &pastToken)
		lastResp, lastErr = resp, attemptErr

		return attemptErr
	})
	if err != nil {
		// A context cancellation/deadline that fired during backoff must
		// surface as the error, never be masked by a stale buffered response
		// (parity with the legacy path, which returns the engine's ctx error).
		if ctx.Err() != nil {
			return nil, callError(err, pastToken)
		}

		// A retryable status that exhausted the budget: return the buffered
		// final response so the caller decodes it. Only a true transport
		// failure (no response kept) surfaces as a bare error.
		if lastResp != nil {
			return lastResp, nil
		}

		return nil, callError(err, pastToken)
	}

	return lastResp, nil
}

// send runs one attempt and records whether it got past the token. Only the
// direct result counts: a marker deeper in the chain is another call's.
func (rt *retryRoundTripper) send(req *http.Request, pastToken *bool) (*http.Response, error) {
	resp, err := rt.base.RoundTrip(req)
	if own, ok := err.(*tokenFailure); ok { //nolint:errorlint // position, not chain
		return resp, own.err
	}

	*pastToken = true

	return resp, err
}

// callError marks the call's final error when nothing got past the token.
func callError(err error, pastToken bool) error {
	if !pastToken {
		return &unsentFailure{err: err}
	}

	// Another call's mark, raised as the cancel cause, is buried.
	if _, ok := err.(*unsentFailure); ok { //nolint:errorlint // position, not chain
		return fmt.Errorf("%w", err)
	}

	return err
}

// slotHeldFor is how long Midaz holds a write's idempotency slot after its claim: the X-TTL
// seconds, or the server default of 300 s. Zero for a safe method, which needs no slot.
func slotHeldFor(req *http.Request) time.Duration {
	if !isUnsafeMethod(req.Method) {
		return 0
	}

	seconds, err := strconv.Atoi(req.Header.Get(ttlHeader))
	if err != nil || seconds <= 0 {
		seconds = 300
	}

	return time.Duration(seconds) * time.Second
}

// resolveOptions produces the per-request effective retry policy: it composes
// the internal "custom policy said retry" predicate with any caller-supplied
// predicate, and applies the no-double-charge gate that forces a single
// attempt for suppressed contexts, keyless unsafe methods outside body-deduped
// creates, and unrewindable bodies.
func (rt *retryRoundTripper) resolveOptions(req *http.Request) retry.Options {
	// Shallow copy: only MaxRetries and ErrorPredicate are mutated here; the
	// RetryableErrors/RetryableHTTPCodes slices are read-only and shared.
	effective := rt.opts

	// Compose the internal retryableCustomPolicyError predicate with any
	// caller-supplied predicate so a custom-policy retry signal is treated as
	// retryable by the engine regardless of HTTP status. This mirrors the
	// predicate wiring in entities/http.go executeRequestWithRetry; the
	// custom-policy DECISION itself lives in attempt(), matching the legacy
	// handleRetryAttemptResponse / handleRequestExecutionError.
	userPredicate := effective.ErrorPredicate
	effective.ErrorPredicate = func(err error) bool {
		if isInternalRetryableError(err) {
			return true
		}

		return userPredicate != nil && userPredicate(err)
	}

	hasIdempotencyKey := strings.TrimSpace(req.Header.Get(idempotencyHeader)) != ""
	unrewindableBody := req.Body != nil && req.GetBody == nil

	keylessUndeduped := isUnsafeMethod(req.Method) && !hasIdempotencyKey && !ledgerDedupesByBody(req)

	if httpRetriesSuppressed(req.Context()) || keylessUndeduped || unrewindableBody {
		effective.MaxRetries = 0
	}

	return effective
}

// attempt runs one wire attempt. It returns:
//
//   - (nil, transportErr)                on a transport failure — no response
//     to keep; the engine classifies the error.
//   - (buffered, retrySignal)            on a retryable status or custom-policy
//     retry — the body is preserved so an exhausted retry still yields a
//     decodable response.
//   - (resp, nil)                        on success, a non-retryable status, or
//     a write 5xx carrying X-Idempotency-Fenced (checked here, not in
//     resolveOptions, because it needs the response; and before the custom
//     policy) — the untouched response, whose body the caller closes.
func (rt *retryRoundTripper) attempt(ctx context.Context, req *http.Request, codes []int, pastToken *bool) (*http.Response, error) {
	attemptReq := req.Clone(ctx)

	// Rewind the body for THIS attempt. Each attempt gets a fresh reader from
	// GetBody so the outer retry never exhausts the payload; the inner auth RT
	// may additionally rewind once for its 401 replay.
	if req.GetBody != nil {
		body, bodyErr := req.GetBody()
		if bodyErr != nil {
			// Non-retryable: a replay we cannot rebuild must not be retried.
			return nil, retry.AsNonRetryable(fmt.Errorf("retry: rewind request body: %w", bodyErr))
		}

		attemptReq.Body = body
	}

	resp, rtErr := rt.send(attemptReq, pastToken)
	if rtErr != nil {
		return nil, rt.classifyTransportError(rtErr)
	}

	// Success: return BEFORE consulting the custom policy, so a 2xx can never be
	// replayed (parity with legacy handleRetryAttemptResponse, which returns nil
	// for status < 400 before the policy is reached).
	if resp.StatusCode < http.StatusBadRequest {
		return resp, nil
	}

	// Checked before the custom policy, which cannot override it, and before the
	// status set. The untouched response is final, decoded by the facade as for
	// any other non-retryable status.
	if isFencedWrite(req.Method, resp) {
		return resp, nil
	}

	// >=400. A custom policy is SUBSTITUTIVE (parity with legacy): when present
	// it fully decides retryability and the default RetryableHTTPCodes set is
	// IGNORED. The RT sits below the facade's error-parsing layer, so the policy
	// receives a status-only error (StatusCode() int), not the parsed SDK error
	// the legacy path passes.
	if rt.customPolicy != nil {
		statusErr := retryableHTTPError{statusCode: resp.StatusCode}
		if rt.customPolicy(resp, statusErr) {
			return bufferRetryableResponse(resp), retryableCustomPolicyError{err: statusErr}
		}

		// Policy declined: suppress the retry (do NOT fall through to the
		// status set). The unbuffered response is final and returned as-is.
		return resp, retry.AsNonRetryable(statusErr)
	}

	// No custom policy: status-based retry via the configured RetryableHTTPCodes.
	if statusRetryable(resp.StatusCode, codes) {
		return bufferRetryableResponse(resp), retryableHTTPError{statusCode: resp.StatusCode}
	}

	// 409/0084 under the key the SDK minted for this call, or keyless: the claim
	// is this call's own earlier attempt (or an identical body), so a retry
	// cannot post twice. Invariant: a keyless unsafe request is still here only
	// on a body-deduped route, because resolveOptions zeroes its retries
	// elsewhere. Any other key's 0084 is returned.
	minted, ok := req.Context().Value(mintedKeyCtx{}).(string)
	key := req.Header.Get(idempotencyHeader)

	if resp.StatusCode == http.StatusConflict && ((ok && minted == key) || key == "") {
		body := bufferResponseBody(resp)

		if sdkerrors.IsIdempotencyError(sdkerrors.DecodeProblemJSON(resp.StatusCode, body, "")) {
			return resp, retryableCustomPolicyError{err: retryableHTTPError{statusCode: resp.StatusCode}}
		}

		return resp, nil
	}

	// Non-retryable failure: hand the untouched response back; the caller
	// (generated client) closes its body.
	return resp, nil
}

// isFencedWrite reports whether resp is a write 5xx carrying
// X-Idempotency-Fenced, whatever its value: the server says the write may have
// landed and holds its key, so a replay is never sent.
func isFencedWrite(method string, resp *http.Response) bool {
	return isUnsafeMethod(method) && resp.StatusCode >= http.StatusInternalServerError &&
		len(resp.Header.Values(idempotencyFencedHeader)) > 0
}

// classifyTransportError applies the custom policy to a transport-layer failure
// (parity with legacy handleRequestExecutionError): when a policy is present it
// SUBSTITUTES for the engine's error classification — true retries, false
// suppresses (AsNonRetryable), which is the "I don't know if the write landed,
// don't replay" defensive move. Without a policy the raw error is handed to the
// engine, which classifies it via RetryableErrors / typed Retryable().
func (rt *retryRoundTripper) classifyTransportError(rtErr error) error {
	if rt.customPolicy == nil {
		return rtErr
	}

	if rt.customPolicy(nil, rtErr) {
		return retryableCustomPolicyError{err: rtErr}
	}

	return retry.AsNonRetryable(rtErr)
}

// bufferRetryableResponse drains resp.Body into memory (returning the
// underlying connection to the pool) and rebuilds resp.Body from the buffered
// bytes. This reconciles two needs on a retryable response: the connection must
// be reusable for the next attempt, AND — if retries exhaust — the final
// response handed back must still carry a decodable body. Bounded at
// maxHTTPResponseBodyBytes so a hostile server cannot pin arbitrary memory
// across retries.
func bufferRetryableResponse(resp *http.Response) *http.Response {
	bufferResponseBody(resp)

	return resp
}

// bufferResponseBody does the draining for bufferRetryableResponse and returns
// the buffered bytes (nil when there is no body).
func bufferResponseBody(resp *http.Response) []byte {
	if resp == nil || resp.Body == nil {
		return nil
	}

	// A read error here is non-actionable: we are about to either discard this
	// response (on retry) or hand the buffered bytes to a decoder (on
	// exhaustion), where a short/corrupt body surfaces as a decode error. This
	// mirrors the best-effort drain in drainAndCloseResponseBody.
	//
	// ponytail: unlike the legacy path (LimitReader max+1 + explicit overflow
	// detection), a retryable error body over maxHTTPResponseBodyBytes is
	// silently truncated here. A >10MB 5xx/problem-JSON is pathological; the
	// truncation surfaces downstream as a decode error, an acceptable terminal
	// outcome for a hostile/broken server. Add the +1 overflow sentinel only if
	// a real backend ever emits legitimate error bodies near the cap.
	//nolint:errcheck // best-effort drain; a short read surfaces downstream as a decode error.
	buf, _ := io.ReadAll(io.LimitReader(resp.Body, maxHTTPResponseBodyBytes))
	_ = resp.Body.Close()

	resp.Body = io.NopCloser(bytes.NewReader(buf))
	resp.ContentLength = int64(len(buf))

	return buf
}

// statusRetryable reports whether status is in the configured retryable set.
func statusRetryable(status int, codes []int) bool {
	for _, code := range codes {
		if status == code {
			return true
		}
	}

	return false
}
