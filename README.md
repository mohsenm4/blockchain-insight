# blockchain-insight

[![CI](https://github.com/mohsenm4/blockchain-insight/actions/workflows/ci.yml/badge.svg)](https://github.com/mohsenm4/blockchain-insight/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/mohsenm4/blockchain-insight)](https://goreportcard.com/report/github.com/mohsenm4/blockchain-insight)
[![Go Version](https://img.shields.io/github/go-mod/go-version/mohsenm4/blockchain-insight)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](https://opensource.org/licenses/MIT)

A deposit and withdrawal backend for an ERC20 token on Ethereum (Sepolia), written in Go with Postgres — the core of a crypto exchange's wallet service.

It watches the chain for token transfers to users' deposit addresses, waits for confirmations, follows deposits through reorgs, and credits each deposit to the user's balance exactly once. Withdrawals take the amount from that balance, and they are idempotent: a retried request never pays twice.

This is a personal project used to practice production-grade Go. It started as a small block explorer, and the explorer endpoints are still here.

## How a deposit becomes money

```text
                 N blocks on top,          one DB transaction
  Transfer  ──►  pending  ──────────────►  confirmed  ──────────────►  credited
                    │      same block hash             + balances
                    │
                    └──► reverted   (reorg: the tx is in no block, or it failed)
```

1. **Watch** (`internal/watch`) — every 10 s, reads the ERC20 `Transfer` logs of Sepolia USDC, 5 blocks behind the head. A transfer to one of our deposit addresses (`POST /watch`) is saved as `pending`, with its block number and block hash. The deposits and the watcher's cursor are saved in one transaction, so after a restart the watcher goes on from the last block it finished, and no block is skipped. If the main node fails (for example, it has pruned old blocks), the archive node (`ARCHIVE_RPC_URL`) is asked.
2. **Confirm** (`internal/confirm`) — every 10 s, a `pending` deposit with `CONFIRMATIONS` blocks on top of it (default 12) is checked again: if its block hash is still the same, it becomes `confirmed`.
3. **Reorg** — if the block hash changed, the block was replaced. The tracker asks the node for the tx receipt:
   - the tx is in another block → the deposit moves there and counts its confirmations again;
   - the tx is in no block, or it failed → the deposit becomes `reverted`. If the tx comes back later, the watcher records it again and the `reverted` row is `pending` again.
4. **Credit** — `confirmed` → `credited`, and the amount is added to `balances`, in one DB transaction. The status change is `UPDATE … WHERE status = 'confirmed'`, so a deposit is credited once, even with two workers.
5. **Reversal** — a block can still be replaced until it is final (`FINALITY` blocks, default 64). Every 10 s, the credited deposits in that window are checked again. If the block hash changed and the transfer is not on the chain any more (the tx is in no block, failed, or the transfer is not in its new block), the credited row is **not edited**: a `deposit_reversals` row is added and the amount is taken back from `balances`, in one DB transaction, once per deposit. If the user has already spent it (balance too low), nothing is taken, the reversal is saved as `needs_review`, and an error is logged for a person to handle. If the transfer *is* in the new block, nothing changes, and the watcher does not record that copy again (it would be credited twice).

## Withdrawals

- `POST /send` needs an `idempotency_key`. There is one withdrawal row per `(user_id, idempotency_key)`, so the same key never signs a second tx.
- The amount comes out of `balances` in the same transaction that creates the withdrawal, with `UPDATE … WHERE amount >= x`, so two withdrawals at the same time can't spend the same money. Not enough balance → 422, and nothing is written. A `failed` withdrawal gives the amount back, once.
- States: `queued` → `signed` → `broadcast` → `confirmed`, or `failed` when no tx was sent or the tx failed on chain. The signed tx is saved **before** it is broadcast.
- If the broadcast fails or is cut off, the service asks the chain whether the tx left, and only ever resends the same signed tx (same nonce), so it pays at most once.
- The hot wallet's nonce comes from a nonce manager: it reads `PendingNonceAt` once, then counts up in memory under a mutex, and reads it again after a tx that may never reach the network.
- `GET /tx/:hash` returns `pending`, `mined` or `failed`, from the tx receipt.
- **Rate limit** — with `REDIS_URL` set, each user gets `SEND_LIMIT` requests to `POST /send` per minute (default 5). Over the limit → 429 with `Retry-After`, before any row is written. Retries with the same key count too. Redis down or hanging → 503 within 200 ms, also before any row is written.
- **Confirm** — every 10 s, each `broadcast` withdrawal's receipt is read. No receipt: not in a block yet, wait. Once its block has `CONFIRMATIONS` blocks on top: status 1 → `confirmed`; status 0 → `failed`, and the amount goes back to `balances` in the same DB transaction. A failed tx also waits for the confirmations, since after a reorg it could land again and succeed.

## Status

Actively developed. Runs against Sepolia. `v2.0.0` is the deposit and withdrawal pipeline above.

CI checks that `go.mod` is tidy, builds and vets with and without the `swagger` tag, checks that `docs/` matches the handlers, and runs golangci-lint. The tests run with the race detector and shuffled order against real Postgres 16 and Redis 7, after the migrations go up, all the way down, and up again; a skipped ledger or rate limit test fails the build, and so does coverage under the floor. It also runs govulncheck, builds the Docker image and starts it once. Every Monday it runs again, with the live Sepolia test.

## Endpoints

| Method | Path                        | Description                                                                 |
|--------|-----------------------------|-----------------------------------------------------------------------------|
| GET    | `/last/block`               | Latest block. Response is cached in memory.                                 |
| GET    | `/block/:id`                | Block by number.                                                            |
| GET    | `/balance/:address`         | ETH balance of an address in wei.                                           |
| POST   | `/watch`                    | Assign a deposit address to a user: `{"address", "user_id"}`. 409 if taken. |
| GET    | `/watch/:address/transfers` | Deposits recorded for an address, from Postgres. A reversed one shows `reversed` or `needs_review`. |
| POST   | `/send`                     | Send tokens: `{"user_id", "idempotency_key", "to", "amount"}`. Same key never signs a second tx (it may resend the first one if its state is unknown); 409 while in progress, 422 if reused for a different request or if the balance is too low, 429 over the rate limit. |
| GET    | `/tx/:hash`                 | Status of a sent transaction.                                               |
| GET    | `/healthz`                  | Liveness probe; returns 200 while the HTTP process is alive.                |
| GET    | `/readyz`                   | Readiness probe; checks the configured RPC endpoint and Postgres.           |
| GET    | `/swagger/*`                | Swagger UI for the API (only with the `swagger` build tag).                 |
| GET    | `/debug/pprof/*`            | Go profiling (only when `ENABLE_PPROF=true`).                               |

## Requirements

- Go 1.26 or newer
- Postgres 16 and Redis 7 (both included in the local Docker Compose stack)
- [goose](https://github.com/pressly/goose) only when running the API directly on the host; Compose builds and runs its own one-shot migration service
- An external Ethereum **Sepolia** JSON-RPC endpoint; no local Geth node is required
- A Sepolia hot wallet with test ETH and Sepolia USDC, for `/send`

## Configuration

The server reads `app.env` from the project root when it exists. Environment variables override values in that file. The file is optional when all required settings are provided through environment variables, which is useful for containers and Kubernetes.

```bash
cp app.env.example app.env
# Edit app.env and set PRIVATE_KEY and your RPC provider URL before starting.
```

| Key | Required | What it is |
|---|---|---|
| `RPC_URL` | yes | Primary Sepolia JSON-RPC endpoint (HTTP or HTTPS). |
| `ARCHIVE_RPC_URL` | no | Backup Sepolia endpoint. The watcher tries it only if the primary fails for block-head or transfer-log reads. It must be on the same chain. |
| `EXPECTED_CHAIN_ID` | no | Expected network chain ID (default `11155111`, Sepolia). Startup fails if the primary or backup endpoint reports a different chain. |
| `NETWORK_NAME` | no | Human-readable network name for startup logs (default `ethereum-sepolia`). |
| `PRIVATE_KEY` | yes | Hex private key of the Sepolia hot wallet that signs withdrawals. **Testnet only.** |
| `DATABASE_URL` | yes | Postgres connection string. |
| `TOKEN_ADDRESS` | yes | Sepolia USDC ERC20 contract address used by `/send`; the watcher currently monitors the same hard-coded Sepolia USDC contract. |
| `TIMEOUT_SEC` | no | Maximum duration for one RPC call (default 10 seconds). |
| `CONFIRMATIONS` | no | Blocks on top of a deposit before it is confirmed (default 12). |
| `FINALITY` | no | Blocks after which a credited deposit is no longer checked for a reorg (default 64; must be at least `CONFIRMATIONS`). |
| `REDIS_URL` | no | Redis for the `/send` rate limit, e.g. `redis://localhost:6380/0`. Unset: no rate limit. Redis unavailable: `/send` answers 503. |
| `SEND_LIMIT` | no | `POST /send` requests per user per minute (default 5). |
| `PORT` | no | HTTP listen port (default `5050`). |

Two settings are read only from the process environment, not from `app.env`:

- `APP_ENV=production` — JSON logs at Info level. Anything else: text logs at Debug level, with source lines.
- `ENABLE_PPROF=true` — mounts `/debug/pprof/`.

## Run locally

For a host-run Go process, start Postgres and Redis, apply migrations, then start the API:

```bash
cp app.env.example app.env
# Edit app.env: set PRIVATE_KEY and a real Sepolia RPC provider URL.
docker compose up -d postgres redis
goose -dir migrations postgres "postgres://insight:insight@localhost:5433/ledger?sslmode=disable" up
go run ./cmd
```

The server listens on `:5050` by default (or the configured `PORT`). On startup it checks the primary RPC chain ID and latest block number. The expected chain ID defaults to Sepolia (`11155111`), so a mainnet or wrong-network endpoint is rejected before the sender is initialized.

## Run the full local stack with Docker Compose

The Compose stack contains the API, Postgres, Redis, and a one-shot Goose migration service. It deliberately does **not** run Geth; the application connects to an external Sepolia RPC provider configured in `app.env`.

```bash
cp app.env.example app.env
# Edit app.env and set PRIVATE_KEY plus a valid Sepolia RPC URL.
docker compose up --build
```

Compose waits for Postgres to become healthy, applies database migrations, and then starts the API. Redis starts alongside the stack but is not a startup/readiness gate: the API can serve reads and watch deposits while `/send` fails closed if Redis is unavailable. The API container's readiness check uses `/readyz`. Stop the stack with:

```bash
docker compose down
```

Postgres data survives `docker compose down` in the `pgdata` volume. Use `docker compose down -v` only when you intend to delete the local database.

## Kubernetes example

A sample API Deployment, Service, ConfigMap, and secret template live in [`deploy/k8s/`](deploy/k8s/). The example expects externally managed Postgres and Redis plus an external Sepolia RPC provider; it does not deploy Geth. Follow [`deploy/k8s/README.md`](deploy/k8s/README.md) and never commit the filled-in Secret manifest.

Example:

```bash
curl http://localhost:5050/last/block
curl http://localhost:5050/block/11898946

# give user 1 a deposit address, then list its deposits
curl -X POST http://localhost:5050/watch -H 'Content-Type: application/json' \
  -d '{"address": "<deposit address>", "user_id": 1}'
curl http://localhost:5050/watch/<deposit address>/transfers
```

## Swagger docs

Swagger UI is compiled in only when built with the `swagger` build tag. This keeps the default binary small and avoids shipping doc handlers to production.

```bash
# with Swagger UI at /swagger/index.html
go run -tags swagger ./cmd

# without (default)
go run ./cmd
```

The `Makefile` also exposes `make docker-build`, `make docker-run`, and `make docker-stop` for running the image without Compose. Those direct Docker targets expect an `app.env` file on the host.

## Database

The ledger runs on Postgres 16 from `docker-compose.yml`. Data lives in the named volume `pgdata`, so it survives `docker compose down` (use `down -v` to wipe it).

The host port is **5433**, not 5432, so it does not clash with a local Postgres install.

Tables: `deposits`, `deposit_addresses`, `watcher_cursor`, `withdrawals`, `balances`, `deposit_reversals`. The design, the state machines and the reasons are in [docs/ledger-schema.md](docs/ledger-schema.md). The withdrawal retry guarantees and failure cases are explained in [docs/exactly-once-business-effects.md](docs/exactly-once-business-effects.md).

Migrations live in `migrations/` and run with [goose](https://github.com/pressly/goose):

```bash
go install github.com/pressly/goose/v3/cmd/goose@latest

docker compose up -d postgres
goose -dir migrations postgres "postgres://insight:insight@localhost:5433/ledger?sslmode=disable" up
```

Inspect the schema:

```bash
docker compose exec postgres psql -U insight -d ledger -c '\d deposits'
```

Run the ledger tests against it:

```bash
TEST_DATABASE_URL="postgres://insight:insight@localhost:5433/ledger?sslmode=disable" go test ./internal/ledger/
```

## Redis

`docker-compose.yml` runs Redis 7 for the `/send` rate limit. The host port is **6380**, not 6379, so it does not clash with a local Redis. There is no volume: a counter lives one minute, so losing it on a restart is fine.

Run the rate limit tests against it:

```bash
docker compose up -d redis
TEST_REDIS_URL="redis://localhost:6380/0" go test ./internal/ratelimit/
```

## Project layout

```text
cmd/                 entry point: API server, watcher and confirmation tracker
cmd/tools/           small CLIs from building the pipeline (filter: print Transfer logs,
                     rawtx: build and sign a tx by hand, send: send tokens)
config/              viper-based config loader
internal/api/        HTTP server, handlers, cache middleware, watcher start
internal/watch/      polls ERC20 Transfer logs, falls back to an archive node
internal/confirm/    deposit confirmations, reorgs, crediting, reversals; withdrawal settling
internal/ledger/     Postgres: deposits, cursor, withdrawals, balances
internal/sender/     signs and broadcasts ERC20 transfers
internal/nonce/      nonce manager for the hot wallet
internal/ratelimit/  per-user request counter in Redis (fixed window)
internal/enth/       Ethereum client wrapper (go-ethereum)
internal/contracts/  ERC20 bindings (abigen)
internal/logging/    slog setup (JSON in production)
internal/models/     response types
internal/utils/      formatting helpers
docs/                Swagger files and the ledger schema
migrations/          goose SQL migrations
```

## Design notes

- **Money is never a float**: amounts are `NUMERIC(78,0)` in Postgres and `*big.Int` in Go.
- **Exactly once**: `UNIQUE (tx_hash, log_index)` for deposits and `UNIQUE (user_id, idempotency_key)` for withdrawals. Every status change is a conditional `UPDATE … WHERE status = …`, and the code checks how many rows it changed.
- **A balance is spent once**: the withdrawal row and the debit are one transaction, and the debit is `UPDATE balances … WHERE amount >= x`. A second withdrawal waits for the row lock, then checks the new amount.
- **Two facts, two statuses**: `confirmed` is a chain fact, `credited` is a money fact. Each step credits first, then confirms, so a deposit left `confirmed` by a crash is credited the next time.
- **Sign → save → broadcast**: the signed tx is in the database before it goes to the network, so after a crash the service knows which tx may have left.
- **Rate limit**: a fixed window per user. `INCR` counts, `EXPIRE … NX` starts the window at the first request, and both run in one `MULTI`, so a crash can't leave a counter without a TTL (that user would be blocked forever).
- **Redis down → fail closed**: `/send` answers 503 instead of skipping the limit. Failing open would let anyone who can take Redis down switch the limit off, and a 503 can be retried, while tokens that left on chain cannot come back. Each check gives up after 200 ms: the client obeys context deadlines (`ContextTimeoutEnabled`); without that, go-redis waits its own read timeout on every retry, and a Redis that hangs held each `/send` for 40 s.
- **A hung node is an error**: every RPC call gives up after `TIMEOUT_SEC`. A node that takes the request and never answers gives no error by itself, so without the timeout the watcher and the trackers waited on one call forever, even after the node came back, without a log line, and the archive fallback never ran.
- **Cache**: `patrickmn/go-cache` in front of `/last/block`. TTL trades staleness for RPC cost.
- **Cache stampede**: guarded by `golang.org/x/sync/singleflight` so a single expired key does not fan out N concurrent RPC calls.
- **Testing**: the chain and the store are interfaces (`EthClient`, `watch.Source`, `confirm.Chain`, `confirm.Store`), so the logic is tested against fakes without a real node. The race detector runs on every CI build.

## Roadmap

- Withdrawals: detect a dropped tx (never mined, and its nonce taken by another tx). Now it stays `broadcast`.
- Redis: a lock for the withdrawal worker
- Optional self-hosted Sepolia node (snap sync) with Prometheus and Grafana; current deployments use external Sepolia RPC providers
- The watched token (Sepolia USDC) from config instead of code
- Production Kubernetes manifests and managed Postgres/Redis integration

## License

MIT
