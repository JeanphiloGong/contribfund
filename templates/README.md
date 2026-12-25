# Official template builds

Each template has its own repository and pins the SDK. The lock records the exact commit and SHA-256 of the canonical artifact including compiler inputs, creation code, ABI and documentation. Only build reviewed official repositories. Work from the platform root with REPOS set to the absolute directory containing the five clean checkouts at the locked commits.

```bash
set -eo pipefail
for name in corporate cooperative dao subscription lifetime; do
  (cd "$REPOS/contribfund-$name"
   git submodule update --init
   forge test
   forge build --force --build-info --skip test --extra-output userdoc devdoc)
done
python3 templates/assemble.py "$REPOS"
export CONTRACT_CATALOG="$PWD/templates/dist/catalog.json"
```

Ship `templates/dist` with the platform. The read-only catalog includes each template's own compiler input. Each `<kind>.json` contains the deployable ABI and bytecode. The Corporate constructor takes a plan and signature in addition to name, symbol, currency and admin. The project creation worker verifies the signed allocation and uses `CORPORATE_ARTIFACT`. From the platform root set `export CORPORATE_ARTIFACT="$PWD/templates/dist/corporate.json"` before starting the backend.

The SDK supplies the test currency in `test/fixtures/Asset.sol`. For the B and D test scripts set `REPOS` to the parent directory of the private repositories. Use the SDK commit recorded in the Corporate manifest. The platform deploys the assembled Corporate bytecode once, including the founder allocation.

Confirm a fresh isolated build before changing a pin. The digest uses the `artifact` and `digest` functions in `assemble.py`. Keep older release bundles for previous deployments. The registry matches creation code and canonical ABI arguments. A match alone grants no authorization, listing or repository access.

## Database and checkout

The project schema expects an allocation and founder signature at creation. Use a fresh isolated database for replay. Keep existing databases intact until their pending deployments and history have a migration plan. The public platform checkout needs read access to the private repositories to rebuild the bundle.

Market tests use the SDK and organization templates pinned as direct Git submodules. Run `git submodule update --init` at the repository root and `forge test` inside `contracts`.
