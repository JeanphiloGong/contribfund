#!/usr/bin/env bash
# Replay D.01 V4 against disposable Anvil and the real contribution package.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
export LAB_DIR
LAB_DIR=$(mktemp -d)
node=
cleanup() {
    if [[ -n $node ]]; then kill "$node" 2>/dev/null || true; wait "$node" || true; fi
    find "$LAB_DIR" -depth -delete
}
trap cleanup EXIT
anvil --chain-id 44005 --host 127.0.0.1 --port 0 --mnemonic-random \
    --config-out "$LAB_DIR/accounts" >"$LAB_DIR/anvil.log" &
node=$!
for _ in $(seq 1 50); do
    endpoint=$(awk '/^Listening on 127[.]0[.]0[.]1:/ {print $3; exit}' "$LAB_DIR/anvil.log")
    [[ -n ${endpoint:-} ]] && break
    sleep 0.1
done
export ETH_RPC_URL="http://${endpoint:?Anvil failed to start}"
owner=$(jq -er '.available_accounts[0]' "$LAB_DIR/accounts")
recipient=$(jq -er '.available_accounts[1]' "$LAB_DIR/accounts")
deploy() {
    (cd ../contracts && forge create --offline \
        --rpc-url "$ETH_RPC_URL" --unlocked --from "$owner" --broadcast --json "$@") |
        jq -er .deployedTo
}
asset=$(deploy test/Lifecycle.t.sol:Asset)
token=$(deploy src/templates/corporate/Corporate.sol:Corporate \
    --constructor-args jean/CF-Lab CFLAB "$asset" "$owner")
cast send --rpc-url "$ETH_RPC_URL" --unlocked --from "$owner" "$token" \
    'configure((uint256,address,uint256,uint256,uint256,uint256))' \
    "(1000000000,$owner,300000000,400000000,200000000,100000000)" >/dev/null
cast send --rpc-url "$ETH_RPC_URL" --unlocked --from "$owner" "$token" \
    'issueFounders()' >/dev/null

id=11111111-1111-4111-8111-111111111111
lock=0x0000000000000000000000000000000011111111111141118111111111111111
amount=50000000
hash=$(cast send --rpc-url "$ETH_RPC_URL" --unlocked --from "$owner" "$token" \
    'reserveReward(bytes32,address,uint256)' "$lock" "$recipient" "$amount" --json |
    jq -er .transactionHash)
cast rpc --rpc-url "$ETH_RPC_URL" anvil_mine 0x80 >/dev/null
(
    RESERVATION_RPC_URL="$ETH_RPC_URL" \
    RESERVATION_HASH="$hash" \
    RESERVATION_ID="$id" \
    RESERVATION_OWNER="$owner" \
    RESERVATION_TOKEN="$token" \
    RESERVATION_RECIPIENT="$recipient" \
    RESERVATION_AMOUNT="$amount" \
    go test ./internal/contribution -run '^TestFinalReservation(Integration|Unknown)$' -count=1
)
echo "Final reservation verification passed."
