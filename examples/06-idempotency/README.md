# 06-idempotency

Demonstrates the idempotency surface — the modes for the
`X-Idempotency` request header on unsafe (POST/PUT/PATCH/DELETE)
requests.

## What this demonstrates

1. **No key (default)** — the SDK sends no random `X-Idempotency` (the demo
   creates an organization, which carries no key). A keyless `/v1` annotation,
   block or unblock create sends a key derived from the request (SHA-256 of
   method, path and body), so the same request sent again returns the first
   outcome, while block and unblock with one body never share the ledger's
   `/v1` slot (the ledger's `/v1` keyless slot ignores the action). Every other
   transaction create sends no key and the ledger dedupes it by body. Two
   intentional transactions with identical requests inside the ledger's
   idempotency window are answered with the first one: pass a distinct key
   (mode 2) for each. Opt in to a random UUID per create, update and delete
   with `midaz.WithIdempotency(true)` or `MIDAZ_IDEMPOTENCY=true`
   (except the `V2.AccountPlans` writes other than `Create`, which never send
   a key, and the fee families described below; no `V2.AccountPlans` write is
   retried automatically).

2. **Caller-supplied key** — `sdkctx.WithIdempotencyKey(ctx, "stable-key")`
   makes the SDK emit the caller's key. The recommended pattern for
   at-least-once producers (saga steps, outbox rows, UI submissions).

3. **Precedence rule** — an explicit key set via `WithIdempotencyKey`
   ALWAYS wins over `WithoutAutoIdempotency` (which only stops the random key
   of a client opted in with `midaz.WithIdempotency(true)`, never the `/v1`
   annotation, block or unblock derived key). Useful when middleware
   blanket-applies suppression but a specific call-site wants
   idempotency back on.

Global default: auto-idempotency is off; `midaz.WithIdempotency(true)` turns
on a random key per create, update and delete request for the client lifetime.
The `V2.AccountPlans` writes other than `Create` are the exception: they never
send a key, with or without the option or a context key. `V2.AccountPlans.Create`
follows the option, and no `V2.AccountPlans` write is retried automatically,
nor are `BillingPackages.Update` and `V2.CustomFieldDefinitions.Create`, with or without a key.
`V2.CustomFieldDefinitions.Update` and `Validate` send no key, not even a
context key, and go out once.
The fee families follow their own rule: `V2.FeeCharges.Charge` always sends a
key and is refused locally without one (the option supplies a generated key,
new per call); `V2.FeeDebts.Collect` sends one only when supplied or
generated; `V2.BillingCharges.Charge` and the two cancels
(`V2.FeeCharges.Cancel`, `V2.BillingCharges.Cancel`) never send one, not even a
context key, and are never retried by the retry layer.

## When to use this pattern

Always carry a distinct stable key (Mode 2) for financial movements that
are intentionally identical to an earlier one; otherwise the ledger's body
dedupe (Mode 1 — default) answers them with the first outcome.

## How to run

```bash
go run ./examples/06-idempotency
```

Requires a local Midaz stack with auth disabled. The example creates
3 organizations (one per demo). Re-running with the same
caller-supplied key (Mode 2) will not produce a duplicate.

## Expected output

```
--- No idempotency key (default) ---
created with NO X-Idempotency header on the wire
--- Caller-supplied idempotency key ---
created with X-Idempotency=demo-stable-key-001 (re-runs are safe)
--- Explicit key wins over suppression ---
created with X-Idempotency=demo-overrides-suppression-002
```

## Related

- `pkg/sdkctx` godoc — full reference for `WithIdempotencyKey` /
  `WithoutAutoIdempotency` and the related observability helpers.
- `midaz.WithIdempotency` — global opt-in switch.
