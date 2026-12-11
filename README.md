# ContribFund

ContribFund lets repository maintainers award on-chain shares to contributors after reviewing merged pull requests. Contributors can hold their shares or redeem part of their balance for tUSD8 on Aevum Testnet.

A maintainer creates a repository in ContribFund and can browse it as soon as Gitea finishes provisioning. ContribFund deploys a separate `ContribShare` contract asynchronously. After the maintainer funds it, the app verifies PR merges, reads the repository's share rules, and records the maintainer's award. The maintainer signs the issuance with their wallet. The contract prevents a second issuance for the same contribution and redeems shares at 1:1 against the tUSD8 reserve. The demo uses testnet assets.

## Aevum Testnet demo

### Build and test

Use Node.js 22, the Go version in [backend/go.mod](backend/go.mod), Foundry, PostgreSQL 16, and Gitea 1.24.6.

```sh
git submodule update --init --recursive
(cd contracts && forge test && forge build)
(cd backend && go test -race ./...)
(cd web && npm ci)
```

### Configure the services

Create an empty PostgreSQL database and apply the migrations from the repository root.

```sh
for migration in backend/migrations/*.sql; do
  psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f "$migration" || exit 1
done
```

Create two Gitea accounts for the demo maintainer and contributor. Register a confidential OAuth application with callback `<WEB_ORIGIN>/api/v1/auth/gitea/callback`. Create an admin API token for ContribFund to provision user-owned repositories and make PR calls under the authenticated Gitea identity. In Gitea, configure a system webhook for Pull Request events with JSON content. Its URL must reach the API's `/api/v1/integrations/gitea/webhooks` and its secret must match `GITEA_WEBHOOK_SECRET`.

| Go API environment variable | Value |
| --- | --- |
| `DATABASE_URL` | PostgreSQL connection URL |
| `HTTP_ADDR` | API listen address, default `127.0.0.1:8080` |
| `WEB_ORIGIN` | The public HTTPS origin of the Next.js site, or `http://localhost:3000` for development |
| `GITEA_API_ORIGIN` | Gitea base URL |
| `GITEA_ADMIN_TOKEN` | Gitea service administrator token |
| `GITEA_WEBHOOK_SECRET` | Secret shared with the Gitea webhook |
| `GITEA_CLIENT_ID`, `GITEA_CLIENT_SECRET` | Confidential OAuth application credentials |
| `GITEA_AUTH_URL` | Gitea URL ending in `/login/oauth/authorize` |
| `GITEA_TOKEN_URL` | Gitea URL ending in `/login/oauth/access_token` |
| `GITEA_USER_URL` | Gitea URL ending in `/api/v1/user` |
| `GITEA_REDIRECT_URL` | Registered callback URL on the Next.js origin |
| `AEVUM_RPC_URL` | `https://rpc-test.qday.info` |
| `TUSD8_ADDRESS` | `0x456569838f1d43009A91ebA4263147Afd7233483` |
| `AEVUM_DEPLOYER_KEY` | Private key of the dedicated, funded testnet deployer |
| `CONTRIBSHARE_ARTIFACT` | Absolute path to `contracts/out/ContribShare.sol/ContribShare.json` |

Start the Go API with the values above. In a second terminal, configure the Next.js rewrite to reach that API. Set these Next.js variables before building the front end.

```sh
# API terminal
(cd backend && go run ./cmd/api)

# Web terminal
export CONTRIBFUND_API_ORIGIN=http://127.0.0.1:8080
export NEXT_PUBLIC_AEVUM_RPC_URL=https://rpc-test.qday.info
(cd web && npm run build && npm start)
```

For a local rehearsal, run `anvil --chain-id 44005` and deploy `test/ContribShare.t.sol:MockTUSD8` using Foundry. Set both RPC variables to the Anvil URL, set `TUSD8_ADDRESS` to the mock address, and mint test tokens to the maintainer. The deployer and both signing wallets need native test gas. [Aevum developer guide](https://qday.io/build)

### Walk through one repository

1. Log in as the maintainer, bind an Aevum Testnet wallet, and create a repository in ContribFund. The repository page displays the contract address and deployment receipt after confirmation.
2. Commit the rules below on the repository's default branch. Use the maintainer's numeric `giteaUserId` from `/api/v1/me` in place of `17`. Grant the contributor write access to the demo repository.
3. Deposit 10 tUSD8 from the maintainer wallet. The browser requests an ERC-20 allowance if required and then submits the deposit.
4. Log in as the contributor and bind a separate wallet. Push changes to two branches and open two PRs from the ContribFund repository page. As maintainer, review and merge the PRs, then enter a reason and sign awards of 3 shares and 1.5 shares.
5. On the same project page, the contributor redeems 1.2 shares. With no previous activity, the contributor retains 3.3 shares and receives 1.2 tUSD8. The treasury holds 8.8 tUSD8.

The amounts in `.contribfund/rules.yaml` use six decimal places.

```yaml
version: 1
base_branch: default
issuance:
  mode: manual_review
  min_shares: 500000
  max_shares: 5000000
  approval_threshold: 1
  approvers:
    - gitea_user_id: 17
```

The submission walkthrough and deployment evidence requirements are in [SUBMISSION.md](SUBMISSION.md).

## License and dependencies

ContribFund is distributed under the MIT license. The pinned Git submodules include Forge Std v1.9.7 (Apache-2.0 OR MIT) and OpenZeppelin Contracts v5.0.2 (MIT). The Go and Node dependencies retain their upstream licenses. Their versions are recorded in `go.mod` and `package-lock.json`. [Project license](LICENSE)
