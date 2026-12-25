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

### Cancel a reward before requesting a merge

Run `backend/scripts/test-cancel-reward.sh` from the repository root as a non-root user. It starts disposable PostgreSQL and Anvil instances, runs migrations 000002–000006 and checks cancellation and re-review. It requires Bash, jq, PostgreSQL server tools, Foundry and the local Solidity dependencies.

For a manual exercise, use `backend/scripts/cancel-reward.sh` with exported `LAB_DB`, `DECISION_ID` and the original `HEAD_SHA`. Only proceed when the review is obsolete, no merge request has been sent and the reservation signer has stopped. A pending CI check or an unknown outcome keeps the decision open.

- Use `unsigned --never-signed` only after the signer confirms no transaction was signed. A missing hash alone proves nothing.
- For a failed reservation, set `ETH_RPC_URL` to the isolated chain 44005 and use `reverted`. It requires a final failed receipt and an empty reservation.
- For a locked reward, use the same local chain and run `begin`. Only after it returns `cancelling`, use its TOKEN and LOCK values to sign the cancellation with the contract owner's local keystore. Keep a fresh private directory for this decision.

```bash
set -euo pipefail
umask 077
LAB_DIR=$(mktemp -d)
export LAB_DIR
cast mktx "$TOKEN" 'cancelReward(bytes32)' "$LOCK" --account "$LAB_ACCOUNT" > "$LAB_DIR/cancel"
hash=$(backend/scripts/cancel-reward.sh record)
test "$(cast keccak "$(cat "$LAB_DIR/cancel")")" = "$hash"
cast publish --async "$(cat "$LAB_DIR/cancel")"
```

After finality, run `backend/scripts/cancel-reward.sh confirm`. If the outcome is unknown, track the stored hash and keep the signed bytes. A reverted cancellation stays in `cancelling` for manual review. Once `cancelled`, retain the old record and use a new decision ID for the newly reviewed commit.

### Verify a merged pull request

From the repository root, export `LAB_DB` for the isolated PostgreSQL database, `GITEA` for the registered Gitea site root and `DECISION_ID` for the original review decision. Run `backend/scripts/verify-merge.sh` with Bash, psql, curl, jq and Go. This exercise uses a public test repository.

The script reads a decision in `merging`, checks the registered repository, default branch, PR number, author and reviewed head, then looks up the actual merge commit. Only a matching merge produces the decision ID, head, author, merge SHA and contribution key for registration. Failed checks leave the decision and any reward lock unchanged.

To reproduce the key alone, run `REPO_ID=42 DEFAULT_BRANCH=main go run ./cmd/merge-key < "$PR_JSON"` from `backend/` with the verified PR response and its actual repository and branch. This calculation alone cannot authorize a reward.

To replay the verification against a simulated Gitea server, set `MERGE_TEST_DATABASE_URL` to a fresh local PostgreSQL database named `cf_merge_test` over a Unix socket, apply migrations 000002–000006 and run `go test -count=1 ./cmd/merge-key` from `backend/`.

### Register a verified contribution

Apply `backend/migrations/000007_contributions.sql` after 000006 in the isolated database. With the same trusted Gitea site and decision settings as above, run `backend/scripts/verify-merge.sh --register` from the repository root. Omitting the flag keeps verification read-only.

A successful registration prints the decision ID. The contribution and decision status change together. A zero reward ends at `no_reward`. A positive reward enters `merged` with its existing reservation intact. Registration creates no payout transaction.

Replaying the same evidence succeeds without output. A different decision claiming the same merge in one project fails with `one_contribution_per_merge`. The losing decision stays in `merging` for manual review.

For the concurrency test, point `CONTRIBUTION_TEST_DATABASE_URL` at a fresh local `cf_contribution_test` database over a Unix socket with migrations 000002–000007 applied. Run `go test -race -count=1 ./cmd/merge-key -run '^TestRegisterContribution$'` from `backend/`. The test uses a simulated Gitea server and two PostgreSQL sessions competing to register the same PR.

### Sign, broadcast and settle a reward

Run `backend/scripts/test-reward-worker.sh` from the repository root for a disposable exercise with PostgreSQL, Anvil, and a simulated Gitea server. It needs Go, Python 3, jq, Foundry, local Solidity dependencies, and PostgreSQL server tools.

For an isolated project, apply migrations 000002–000007 and use a deployed Corporate contract with a separate reward executor. The project owner must grant that account permission with `setRewardExecutor`. From `backend/`, run `go run ./cmd/reward-worker` with the following environment.

| Variable | Value |
|---|---|
| `LAB_DB` | Isolated PostgreSQL connection string |
| `GITEA` | Registered Gitea site root |
| `GITEA_READ_TOKEN` | Optional read-only token for private repositories |
| `ETH_RPC_URL` | Local Anvil endpoint on chain 44005 |
| `REWARD_KEY_FILE` | Restricted file containing the disposable executor's 64 hexadecimal key digits without a prefix. Keep the file outside the repository and separate from the owner and deployment keys. |

Each run takes one pass under a PostgreSQL session lock. It verifies Gitea evidence, records new contributions, and rechecks existing ones. Zero rewards end at `no_reward`. Positive rewards must retain their wallet binding, executor authorization, original reservation and unused contribution key. The worker checks the contract at both finalized and latest blocks.

The worker estimates gas, locks and rechecks the decision and wallet binding, then signs `releaseReward` locally. It stores the signed bytes and transaction hash in `reward_attempts` and marks the decision `submitted` in one transaction. A `stored` log shows the decision ID and hash. Protect the database as anyone with the signed bytes can broadcast it.

Run the same command again to broadcast. Each pass handles existing `submitted` transactions first. The worker verifies the stored signature, hash and contract call, then checks for a receipt and a known transaction before contacting Gitea. Only when both lookups report no result does it recheck the merge, eligibility and nonce and send the original signed bytes. A changed binding blocks a new broadcast. Transactions already sent remain observable.

For a continuous exercise in the isolated environment, run the following loop from `backend/`. Stop with Ctrl+C and restart with the same environment to resume by hash.

```bash
while go run ./cmd/reward-worker; do
    sleep 5
done
```

Use one dedicated executor per database. A `submitted` attempt blocks further signing across restarts to avoid reusing its nonce. After broadcasting on local Anvil, run `cast rpc anvil_mine 0x80` and run the worker again. It waits for the node's finalized height to cover the receipt and checks the canonical block hash before and after reading the reservation and contribution key at that height.

For this Corporate-only database, settlement requires matching `Awarded` and mint `Transfer` events from the original transaction, a released lock and a used contribution key. The worker records the block hash and marks both the attempt and decision `confirmed` in one transaction. The integration test also checks the recipient balance, supply and remaining rewards at the receipt block.

An explicit finalized revert with the original lock still active and the key unused marks the attempt `reverted` and the decision `retry`. Only one additional signature is allowed. A second revert requires manual review. Missing receipts, conflicting evidence and block changes leave both records `submitted`.

The local replay exercises both outcomes. PR 21 retains its original lock after a revert. Once the executor grant is restored and finalized, the worker verifies eligibility again, signs a new payout and broadcasts it on the next pass. The database keeps both transaction hashes, and the chain records one `Awarded` event. PR 22 reverts twice and stays in `retry` without a third signature.

To inspect all attempts for a decision, set `DECISION_ID` to its UUID and run the following query.

```bash
psql -X "$LAB_DB" -v ON_ERROR_STOP=1 -v id="$DECISION_ID" <<'SQL'
SELECT d.status AS decision_status, t.status AS attempt_status, t.tx_hash, t.block_hash
FROM reward_decisions d JOIN reward_attempts t USING (decision_id)
WHERE d.decision_id = :'id' ORDER BY t.created_at;
SQL
```

### Inspect a reward receipt

From the repository root, set `LAB_DB`, `ETH_RPC_URL` and `DECISION_ID` to the isolated database, local chain 44005 endpoint and reward decision UUID. Run `backend/scripts/verify-reward-receipt.sh` with `psql`, `cast` and `jq` installed. It reads the latest payout hash and original decision without accessing the signing key or signed transaction.

The check supports the registered Corporate contracts in this exercise. It requires an `Awarded` event for the decision and contribution key and a `Transfer` from the zero address. Both must come from the project contract in the same transaction and block and match the original recipient and amount.

Exit code 0 reports matching events and the observed block. Code 2 means no receipt yet and code 3 means a revert was observed. Treat other errors as unresolved. The command never changes either database record. The worker handles finality and settlement.

### View personal contribution history

`GET /api/v1/me/contributions` returns an `items` array ordered by decision time, newest first. The session's Gitea user ID determines which contributions are visible, including those in repositories owned by other users. A missing or expired session returns 401. A signed-in author with no contributions receives an empty array.

Each payout attempt has its own row, newest first within a decision. `status` describes the current decision. `attempt` and `txHash` describe the individual transaction. A contribution without a transaction still appears once with both fields null. Zero rewards also have a null recipient. The symbol is `repository@owner`.

The `amount` string is the decision amount in the smallest share unit. A successful retry produces two rows with the same amount and decision status, one for the confirmed transaction and one for the reverted transaction. Count only the confirmed attempt when reporting paid rewards for a given asset.

To exercise the API with separate sessions, set `HISTORY_TEST_DATABASE_URL` to a fresh local `cf_history_test` database over a Unix socket with migrations 000002–000007 applied. From `backend/`, run `go test -race -count=1 ./cmd/api -run '^TestContributionHistory$'`.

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
