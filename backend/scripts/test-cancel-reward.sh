#!/usr/bin/env bash
# Exercise the pre-merge decision lifecycle using private PostgreSQL and Anvil instances.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
export PATH="$(pg_config --bindir):$PATH"
unset PGHOSTADDR PGUSER PGSERVICE PGPORT
LAB_DIR=$(mktemp -d)
export LAB_DIR
export LAB_DB="host=$LAB_DIR dbname=postgres"
cleanup_lab() {
    if [[ -n $node ]]; then
        kill "$node" 2>/dev/null || true
        wait "$node" || true
    fi
    if [[ -f $LAB_DIR/db/postmaster.pid ]]; then
        pg_ctl -D "$LAB_DIR/db" -m fast stop >/dev/null
    fi
    find "$LAB_DIR" -depth -delete
}
node=
trap cleanup_lab EXIT
anvil --chain-id 44005 --host 127.0.0.1 --port 0 --mnemonic-random \
    --config-out "$LAB_DIR/accounts" > "$LAB_DIR/anvil.log" &
node=$!
initdb -D "$LAB_DIR/db" -A trust --no-locale -E UTF8 >/dev/null
pg_ctl -D "$LAB_DIR/db" -l "$LAB_DIR/postgres.log" -o "-k $LAB_DIR -h ''" start >/dev/null
lab_sql() { psql -XqAt -v ON_ERROR_STOP=1 "$LAB_DB" "$@"; }
for migration in migrations/00000[2-6]_*.sql; do lab_sql -f "$migration"; done

endpoint=$(awk '/^Listening on 127[.]0[.]0[.]1:/ {print $3; exit}' "$LAB_DIR/anvil.log")
export ETH_RPC_URL="http://${endpoint:?Anvil failed to start}"
owner=$(jq -r '.available_accounts[0]' "$LAB_DIR/accounts")
author=$(jq -r '.available_accounts[1]' "$LAB_DIR/accounts")
repos=${REPOS:-"$(realpath ../../../..)"}
asset=$(cd "$repos/contribfund-sdk" && forge create --offline test/fixtures/Asset.sol:Asset \
    --rpc-url "$ETH_RPC_URL" --unlocked --from "$owner" --broadcast --json | jq -er .deployedTo)
code=$(jq -er '.bytecode.object' ../templates/dist/corporate.json)
args=$(cast abi-encode 'f(string,string,address,address,(uint256,uint256,uint256,uint256,uint256),bytes)' \
    jean/CF-Lab CF-Lab@jean "$asset" "$owner" '(1000000000,300000000,400000000,200000000,100000000)' 0x)
token=$(cast send --rpc-url "$ETH_RPC_URL" --unlocked --from "$owner" --json \
    --create "$code${args#0x}" | jq -er .contractAddress)
send_to_token() { cast send --unlocked --from "$owner" "$token" "$@" --json | jq -er .transactionHash; }

lab_sql -v token="$token" -v owner="$owner" <<'SQL'
INSERT INTO users(user_id,gitea_user_id,gitea_login,created_at,updated_at)
VALUES(gen_random_uuid(),1,'jean',now(),now()) RETURNING user_id \gset
INSERT INTO projects(project_id,owner_id,gitea_owner,name,description,idempotency_key,request_hash)
VALUES(gen_random_uuid(),:'user_id','jean','CF-Lab','','key','hash') RETURNING project_id \gset
INSERT INTO project_contracts(project_id,chain_id,allocation,plan_signature,initial_owner,status,
    signed_transaction,deployment_tx_hash,contract_address)
VALUES(:'project_id',44005,'{"cap":"1000000000","initial":"300000000","incentive":"400000000","funding":"200000000","unallocated":"100000000"}',decode(repeat('00',65),'hex'),:'owner','deployed','fixture','0x1',:'token');
SQL
insert_review() {
    lab_sql -v author="$author" -v head="$1" -v amount="${2:-50000000}" <<'SQL'
INSERT INTO reward_decisions(decision_id,project_id,pr_number,head_sha,reviewer_id,
    recipient_id,recipient,amount,reason,status)
SELECT gen_random_uuid(),project_id,17,:'head',owner_id,2,:'author',:amount,'fix','reserving'
FROM projects RETURNING decision_id;
SQL
}
expect_rejection() {
    if "$@" >"$LAB_DIR/rejected" 2>&1; then
        echo "Unexpected success: $*" >&2
        exit 1
    fi
}

tool=./scripts/cancel-reward.sh
export HEAD_SHA=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa DECISION_ID
DECISION_ID=$(insert_review "$HEAD_SHA")
expect_rejection "$tool" unsigned
HEAD_SHA=other expect_rejection "$tool" unsigned --never-signed
"$tool" unsigned --never-signed
expect_rejection "$tool" unsigned --never-signed

# A failed reservation can only be closed after the failure is final.
DECISION_ID=$(insert_review "$HEAD_SHA" 401000000)
lock=0x00000000000000000000000000000000${DECISION_ID//-/}
failed=$(cast send --unlocked --from "$owner" "$token" 'reserveReward(bytes32,address,uint256)' \
    "$lock" "$author" 401000000 --gas-limit 200000 --async)
lab_sql -c "UPDATE reward_decisions SET reserve_tx_hash='$failed' WHERE decision_id='$DECISION_ID'"
expect_rejection "$tool" reverted
cast rpc anvil_mine 0x80 >/dev/null
expect_rejection "$tool" begin
"$tool" reverted

HEAD_SHA=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
DECISION_ID=$(insert_review "$HEAD_SHA")
lock=0x00000000000000000000000000000000${DECISION_ID//-/}
hash=$(send_to_token 'reserveReward(bytes32,address,uint256)' "$lock" "$author" 50000000)
lab_sql -c "UPDATE reward_decisions SET reserve_tx_hash='$hash' WHERE decision_id='$DECISION_ID'"
expect_rejection "$tool" unsigned --never-signed
expect_rejection "$tool" begin
cast rpc anvil_mine 0x80 >/dev/null
expect_rejection "$tool" reverted
"$tool" begin
expect_rejection "$tool" begin
[[ -z $(lab_sql -c "UPDATE reward_decisions SET status='merging' WHERE status='reserving' RETURNING decision_id") ]]
expect_rejection insert_review new
grep -q one_live_decision "$LAB_DIR/rejected"

sign_cancellation() {
    cast mktx "$token" 'cancelReward(bytes32)' "$lock" --private-key \
        "$(jq -r ".private_keys[$1]" "$LAB_DIR/accounts")" --gas-limit 200000 > "$LAB_DIR/cancel"
}
sign_cancellation 1
expect_rejection "$tool" record
sign_cancellation 0
cancel=$("$tool" record)
expect_rejection "$tool" record
expect_rejection "$tool" confirm
[[ $(cast publish --async "$(cat "$LAB_DIR/cancel")") == "$cancel" ]]
expect_rejection "$tool" confirm
expect_rejection insert_review new
cast rpc anvil_mine 0x80 >/dev/null
"$tool" confirm
expect_rejection "$tool" confirm
[[ $(cast call "$token" 'lockedRewards()(uint256)') == 0 ]]
[[ $(cast call "$token" 'balanceOf(address)(uint256)' "$author") == 0 ]]
[[ $(cast call "$token" 'remainingRewards()') == "$(cast abi-encode 'f(uint256)' 400000000)" ]]
new=$(insert_review cccccccccccccccccccccccccccccccccccccccc)
[[ $new != "$DECISION_ID" ]]
[[ $(lab_sql -c "SELECT status FROM reward_decisions WHERE decision_id='$DECISION_ID' AND cancel_tx_hash='$cancel'") == cancelled ]]
expect_rejection insert_review duplicate
# A merge that already won the row must remain untouched.
lab_sql -c "UPDATE reward_decisions SET reserve_tx_hash='0x2',status='merging' WHERE decision_id='$new'"
DECISION_ID=$new HEAD_SHA=cccccccccccccccccccccccccccccccccccccccc expect_rejection "$tool" begin
[[ $(lab_sql -c "SELECT status FROM reward_decisions WHERE decision_id='$new'") == merging ]]
echo "Pre-merge cancellation and re-review passed."
