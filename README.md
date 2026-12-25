# ContribFund

[Build the pinned contract templates](templates/README.md) before running the backend. Project creation uses the Corporate deployment artifact and a signed allocation plan.

ContribFund turns verified contributions to a Git repository into project-specific on-chain shares.

A maintainer creates a project through ContribFund, defines the contribution and redemption rules, and funds the project treasury. Contributors work through the connected Gitea repository as usual. After a pull request is reviewed and merged, ContribFund verifies the merge evidence and records the contributor's project share. Contributors can hold their shares or redeem part of them according to the project's published rules.

## Project status

ContribFund is in early development. The backend supports Gitea OAuth, PostgreSQL sessions and wallet binding. Project creation, contract deployment and the Next.js application are not yet integrated.

The initial demonstration targets Aevum Testnet and the `tUSD8` test token. Testnet shares and balances are demonstration assets. This repository does not issue or promise production securities, company equity, or real-world financial returns.

## Product boundaries

- Gitea remains responsible for Git repositories, pull requests, merges, webhooks, and collaboration permissions.
- ContribFund is responsible for project records, contribution verification, share rules, share balances, treasury accounting, and redemption workflows.
- Aevum contracts are responsible for on-chain project shares, treasury state, and test-token settlement once the chain integration is implemented.
- Public project and code browsing can remain available without a wallet. Project creation and asset operations require an authenticated user and a verified wallet.

## Repository layout

```text
contribfund/
├── backend/
│   ├── go.mod
│   ├── cmd/
│   └── internal/
├── web/
│   ├── package.json
│   ├── app/
│   └── components/
└── README.md
```

The Go module is rooted at `backend/`. The Next.js application will be rooted at `web/`. Keeping these project boundaries separate allows the backend and frontend to use their own dependency and test workflows.

## Current implementation

After Gitea login, `GET /api/v1/me` returns the current user and a nullable `walletBinding`. Both wallet endpoints require the session cookie and a browser `Origin` matching `WEB_ORIGIN` exactly. Without that setting, wallet requests are denied.

1. Send `chainId` (44005) and `walletAddress` to `POST /api/v1/wallet-bindings/nonce`. The server returns a ten-minute challenge, not a binding.
2. Sign the exact `message` with the wallet's `personal_sign`, then send the original `chainId`, `walletAddress`, `nonce` and `signature` to `POST /api/v1/wallet-bindings/verify`.
3. A successful verification binds the address and consumes the challenge in one transaction. If the response is lost, read `/api/v1/me` before retrying. This checkpoint supports externally owned accounts only and does not send a blockchain transaction.

## Local development

Run the current backend checkpoint from the backend module root.

```bash
cd backend
go test -race -count=1 ./...
go vet ./...
```

Database tests skip without their dedicated connection strings. Use three separate disposable PostgreSQL databases, never the service database. Apply `migrations/000002_identity.sql` followed by `migrations/000003_wallet_bindings.sql` to each, then `migrations/000004_wallet_challenges.sql` to the wallet database. Set `V2_TEST_DATABASE_URL` for OAuth, `V3_TEST_DATABASE_URL` for the current user and `WALLET_TEST_DATABASE_URL` for wallet binding. Use a fresh OAuth database for each run.

For the local API, apply all three migrations in order to a separate database and set `DATABASE_URL`, the Gitea OAuth settings in `cmd/api/main.go` and `WEB_ORIGIN` (scheme, host and optional port, no trailing slash). Run `go run ./cmd/api` behind a same-origin HTTPS endpoint for the secure session cookie.

### Notification inbox

From `backend/`, apply the notification migration once to a local database
that already has the identity, wallet and project tables (000002–000005).

```bash
psql -X "$DATABASE_URL" -v ON_ERROR_STOP=1 -1 -f migrations/000016_notifications.sql
```

Open `/notifications` from the bell in the web app. The bell counts all
unread messages. Category counts reflect the selected project. Bulk reads
apply to the selected project and category through the newest message shown
when the list was loaded.

Business services deliver messages with `notification.Insert` in their own
database transaction. Use a stable event key per recipient, including the
project or contract identity and the reason for the notification. No sample
messages are generated at startup.

For integration tests, apply the same migrations to a disposable database
and set `NOTIFICATION_TEST_DATABASE_URL` to its connection string. Run
`go test -race -count=1 ./internal/notification ./internal/http/notification`.

### Finalized project events

From `backend/`, use a service database with migrations 000002 through 000005.
Apply `000015_chain_events.sql` once, then run the indexer alongside the API.
It needs only `DATABASE_URL` and `AEVUM_RPC_URL`. The RPC must serve chain 44005,
finalized headers, batched block reads, deployment receipts and historical logs.

```bash
psql -X "$DATABASE_URL" -v ON_ERROR_STOP=1 -1 -f migrations/000015_chain_events.sql
go run ./cmd/indexer
```

The indexer discovers deployed share contracts in `project_contracts`. It includes
the deployment block and tracks transfers, allocation, rewards and quota votes.
`chain_blocks` includes empty blocks. Each batch commits raw `chain_events` and
its `chain_event_cursors` position together. Stop and restart to resume.
An inconsistent block hash leaves the affected cursor unchanged. Check the RPC
and the recorded chain history before resuming. No automatic rollback is performed.

```sql
SELECT chain_id, encode(contract_address, 'hex') AS contract, scope,
       block_number, encode(block_hash, 'hex') AS block_hash
FROM chain_event_cursors ORDER BY block_number;
```

For the recovery test, set `INDEXER_TEST_DATABASE_URL` to a separate disposable
PostgreSQL database with permission to create a schema. Run
`go test -race -count=1 ./internal/indexer`. The test applies the migration
inside its own schema and removes it when finished.

## Planned architecture

```text
web/
  Next.js + React + TypeScript
        │
        ▼
backend/
  Go + chi
  ├── PostgreSQL via pgx
  ├── Gitea REST API and webhooks
  └── Aevum RPC via go-ethereum
        │
        ▼
Aevum Testnet contracts
```

The planned implementation sequence is identity and wallet binding, project records, Gitea repository provisioning, project-token deployment, contribution verification, share issuance, treasury settlement, and redemption. Market transfers and external liquidity are later extensions.

## Documentation

The implementation tutorial and versioned specification are maintained in the companion repository [contribfund-tutorial](https://github.com/JeanphiloGong/contribfund-tutorial).

The initial test settlement network is [Aevum Testnet](https://qday.io/build). The test token and contract addresses will be documented alongside the chain integration checkpoint.

## License

Licensed under the [MIT License](LICENSE).

## 投资者认购（隔离测试）

使用链 ID 44005、支持 `subscribe` 的新 Corporate 部署和六位无手续费结算币。仅在 API 进程配置 `FUNDING_INVESTORS`，每项为 `项目 UUID/用户 UUID`，多项用英文逗号分隔。不配置时仅所有者可查看。重启 API 后将 `/projects/{项目 UUID}/funding` 发给获准测试者，项目详情仍只对所有者开放。此名单只控制站点访问，链上合约可被直接调用。

运行 `backend` 下的 `go run ./cmd/indexer` 补扫历史。钱包绑定后按需授权本次金额，再单独确认认购。浏览器保留本账户原单和交易哈希供刷新后复核，结果未知时先核对钱包记录。授权不会随取消或过期自动撤销。
