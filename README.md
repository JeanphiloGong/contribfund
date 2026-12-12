# ContribFund

ContribFund turns verified contributions to a Git repository into project-specific on-chain shares.

A maintainer creates a project through ContribFund, defines the contribution and redemption rules, and funds the project treasury. Contributors work through the connected Gitea repository as usual. After a pull request is reviewed and merged, ContribFund verifies the merge evidence and records the contributor's project share. Contributors can hold their shares or redeem part of them according to the project's published rules.

## Project status

ContribFund is in early development. The current implementation checkpoint covers the identity domain model and validation rules. PostgreSQL persistence, Gitea OAuth callbacks, project creation APIs, Aevum contracts, and the Next.js application are planned implementation stages.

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

The first backend checkpoint lives under `backend/internal/identity` and defines the core identity models.

- `OAuthState` stores a state digest, return path, expiry time, and consumption time.
- `NewOAuthState` validates the state input and creates the digest-backed domain value.
- `OAuthState.Consume` validates the callback state and produces a consumed value.
- `User` preserves the ContribFund identity and stable Gitea user ID while allowing the Gitea login to change.

The identity checkpoint is intentionally independent of HTTP, PostgreSQL, and Gitea. The next identity stage will add PostgreSQL migrations, transactions, OAuth callbacks, and sessions.

## Local development

Run the current backend checkpoint from the backend module root.

```bash
cd backend
go test -race -count=1 ./...
go vet ./...
```

The repository currently has no frontend application or external-service configuration to run locally.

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
