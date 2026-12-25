# ContribFund

## Contract workspaces

See [the release lock and offline build](templates/README.md). The Solidity SDK and five official templates now live in independent repositories under JeanphiloGong. Develop the market in this platform repository. Use the pinned deployment artifacts for integration tests.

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
