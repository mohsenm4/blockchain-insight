# Exactly-once business effects in the withdrawal pipeline

## Scope

This note documents the withdrawal guarantees implemented in this repository. It does **not** claim that the system provides exactly-once message delivery or a general distributed transaction across PostgreSQL and Ethereum. The practical guarantee is narrower: a client retry using the same `(user_id, idempotency_key)` does not create a second logical withdrawal, and an ambiguous broadcast is recovered using the original signed transaction.

## The failure window

A JSON-RPC `SendTransaction` call can time out after the node has accepted the transaction. The caller cannot infer rejection from the timeout. Signing and broadcasting a fresh transaction on retry could create a second payment if the first transaction was already accepted.

## Implemented safeguards

1. **Request identity:** `withdrawals` has `UNIQUE (user_id, idempotency_key)`. `CreateWithdrawal` inserts the withdrawal and debits the user's balance in one PostgreSQL transaction. A duplicate key returns the existing withdrawal path without another debit.
2. **Request consistency:** `replayWithdrawal` compares the destination and amount with the original request. Reusing a key for different parameters is rejected with HTTP 422.
3. **Persist before external side effect:** the sender signs without broadcasting. The API stores the nonce, transaction hash, and raw signed transaction through `MarkSigned` before calling `Broadcast`.
4. **Ambiguous broadcast recovery:** when broadcast returns an error, the withdrawal remains `signed`. `settleSigned` checks the chain. If the transaction is present, it records `broadcast`; if it is not seen and its nonce remains available, it resends the exact same signed transaction; if another transaction consumed the nonce, it marks this withdrawal failed; if chain state cannot be determined, it leaves the row `signed` for a later retry with the same idempotency key.
5. **State-guarded transitions:** updates require the expected previous status and transaction hash. Failed withdrawals refund the balance in the same database transaction as the state transition, so the refund is not applied twice.

## Failure matrix

| Situation | Stored state / action | Why it is safe |
| --- | --- | --- |
| Same client request is submitted again | Load the original withdrawal | Unique key prevents a second withdrawal row and debit |
| Same key is reused with a different destination or amount | Reject with 422 | A retry cannot silently change the original intent |
| Signing fails | `queued -> failed`; refund | No signed transaction exists to have reached the network |
| Broadcast times out but node accepted tx | Check finds tx; mark `broadcast` | No new transaction is created |
| Broadcast times out and tx is not seen; nonce still free | Resend stored raw transaction | Same signed bytes and nonce, therefore same transaction hash |
| Another transaction consumed the nonce | Mark failed; refund once | The original signed transaction can no longer be included with that nonce |
| RPC state remains unavailable | Keep `signed`; ask client to retry with same key | Unknown is not misclassified as failure |

## Test evidence

`internal/api/send_test.go` covers duplicate requests, key reuse with different parameters, a broadcast timeout where the node already has the transaction, an unknown chain state followed by a retry, and a dropped transaction. The unknown-state retry test also asserts that both broadcast attempts use the same transaction hash and that signing occurs only once.

Run the focused tests with:

```bash
go test ./internal/api ./internal/ledger ./internal/sender
```

Run the race detector with:

```bash
go test -race ./internal/api ./internal/ledger ./internal/sender
```

## Explicit limitations

- This is not a guarantee of exactly-once message delivery. The same HTTP request or network transaction may be attempted more than once.
- The guarantee depends on the client reusing the same idempotency key for retries.
- The current implementation does not include a Transactional Outbox publisher for downstream business events. That would be a separate extension if the service later publishes withdrawal lifecycle events to a broker.
- The current chain check queries the configured Ethereum RPC endpoint; production deployments should consider provider consistency, transaction replacement policy, and operational reconciliation across independent RPC providers.

## Source locations

- `migrations/20261012092932_create_withdrawals.sql` — unique request key and withdrawal row.
- `migrations/20261012160000_create_withdrawals_signed.sql` — persist raw signed transaction before broadcast.
- `internal/ledger/ledger.go` — atomic withdrawal creation/debit, state transitions, and one-time refund.
- `internal/api/send.go` — idempotent request replay and ambiguous broadcast recovery.
- `internal/sender/sender.go` — signing, broadcasting, and chain-state check.
- `internal/api/send_test.go` — retry and failure-mode tests.
