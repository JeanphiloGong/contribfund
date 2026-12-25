#!/usr/bin/env bash
# Replay the single-pass reward worker with PostgreSQL, Anvil and a local Gitea fixture.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
export PATH="$(pg_config --bindir):$PATH"
unset PGHOSTADDR PGUSER PGSERVICE PGPORT GITEA_READ_TOKEN
(cd ../contracts && forge build --offline --quiet)
LAB_DIR=$(mktemp -d)
export LAB_DIR
export LAB_DB="host=$LAB_DIR dbname=postgres"
cleanup_lab() {
    for pid in "$node" "$fixture"; do
        if [[ -n $pid ]]; then
            kill "$pid" 2>/dev/null || true
            wait "$pid" || true
        fi
    done
    if [[ -f $LAB_DIR/db/postmaster.pid ]]; then
        pg_ctl -D "$LAB_DIR/db" -m fast stop >/dev/null
    fi
    find "$LAB_DIR" -depth -delete
}
node=
fixture=
trap cleanup_lab EXIT
anvil --chain-id 44005 --host 127.0.0.1 --port 0 --mnemonic-random \
    --config-out "$LAB_DIR/accounts" > "$LAB_DIR/anvil.log" &
node=$!
initdb -D "$LAB_DIR/db" -A trust --no-locale -E UTF8 >/dev/null
pg_ctl -D "$LAB_DIR/db" -l "$LAB_DIR/postgres.log" -o "-k $LAB_DIR -h ''" start >/dev/null
lab_sql() { psql -XqAt -v ON_ERROR_STOP=1 "$LAB_DB" "$@"; }
for migration in migrations/00000[2-7]_*.sql; do lab_sql -f "$migration"; done

endpoint=$(awk '/^Listening on 127[.]0[.]0[.]1:/ {print $3; exit}' "$LAB_DIR/anvil.log")
export ETH_RPC_URL="http://${endpoint:?Anvil failed to start}"
owner=$(jq -r '.available_accounts[0]' "$LAB_DIR/accounts")
author=$(jq -r '.available_accounts[1]' "$LAB_DIR/accounts")
deploy_contract() {
    (cd ../contracts && forge create --offline --unlocked --from "$owner" --broadcast --json "$@") |
        jq -er .deployedTo
}
asset=$(deploy_contract test/Lifecycle.t.sol:Asset)
token=$(deploy_contract src/templates/corporate/Corporate.sol:Corporate --constructor-args jean/CF-Lab CFLAB "$asset" "$owner")
send_to_token() { cast send --unlocked --from "$owner" "$token" "$@" --json | jq -er .transactionHash; }
send_to_token 'configure((uint256,address,uint256,uint256,uint256,uint256))' \
    "(1000000000,$owner,300000000,400000000,200000000,100000000)" >/dev/null
send_to_token 'issueFounders()' >/dev/null

export REWARD_KEY_FILE="$LAB_DIR/executor"
executor=$(jq -er '.available_accounts[2]' "$LAB_DIR/accounts")
jq -er '.private_keys[2] | sub("^0x";"")' "$LAB_DIR/accounts" > "$REWARD_KEY_FILE"
send_to_token 'setRewardExecutor(address)' "$executor" >/dev/null
decision=11111111-1111-4111-8111-111111111111
lock=0x00000000000000000000000000000000${decision//-/}
hash=$(send_to_token 'reserveReward(bytes32,address,uint256)' "$lock" "$author" 50000000)

lab_sql -v token="$token" -v owner="$owner" -v author="$author" -v decision="$decision" -v hash="$hash" <<'SQL'
INSERT INTO users(user_id,gitea_user_id,gitea_login,created_at,updated_at)
VALUES(gen_random_uuid(),1,'jean',now(),now()) RETURNING user_id AS reviewer \gset
INSERT INTO users(user_id,gitea_user_id,gitea_login,created_at,updated_at)
VALUES(gen_random_uuid(),9,'alice',now(),now()) RETURNING user_id AS alice \gset
INSERT INTO wallet_bindings(binding_id,user_id,chain_id,wallet_address,nonce_hash,verified_at,created_at)
VALUES(gen_random_uuid(),:'alice',44005,:'author',repeat('a',64),now(),now());
INSERT INTO projects(project_id,owner_id,gitea_owner,name,description,gitea_repository_id,idempotency_key,request_hash)
VALUES(gen_random_uuid(),:'reviewer','jean','CF-Lab','',7,'key','hash') RETURNING project_id \gset
INSERT INTO project_contracts(project_id,chain_id,token_symbol,initial_owner,status,
    signed_transaction,deployment_tx_hash,contract_address)
VALUES(:'project_id',44005,'CFLAB',:'owner','deployed','fixture','0x1',:'token');
INSERT INTO reward_decisions(decision_id,project_id,pr_number,head_sha,reviewer_id,
    recipient_id,recipient,amount,reason,status,reserve_tx_hash)
VALUES(:'decision',:'project_id',18,repeat('a',40),:'reviewer',9,:'author',50000000,'fix','merging',:'hash');
INSERT INTO reward_decisions(decision_id,project_id,pr_number,head_sha,reviewer_id,
    recipient_id,amount,reason,status)
SELECT gen_random_uuid(),:'project_id',n,repeat('a',40),:'reviewer',9,0,'review','merging'
FROM unnest(ARRAY[17,19,20]) n;
SQL

# Serve the Gitea fixture and inject RPC failures against the isolated node.
python3 - "$LAB_DIR/url" <<'PY' &
import json, os, sys
from urllib.request import Request, urlopen
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

class Fixture(BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"]))
        method = json.loads(body)["method"]
        if self.path == "/lookup-error" and method == "eth_getTransactionByHash":
            return self.send_error(503)
        request = Request(os.environ["ETH_RPC_URL"], body, {"Content-Type": "application/json"})
        with urlopen(request) as response:
            result = response.read()
        if method == "eth_getTransactionReceipt" and self.path.startswith("/receipt-"):
            reply = json.loads(result)
            receipt = reply["result"]
            awarded = next(log for log in receipt["logs"] if len(log["topics"]) == 4)
            transfer = next(log for log in receipt["logs"] if len(log["topics"]) == 3)
            if self.path == "/receipt-other-contract":
                receipt["to"] = receipt["from"]
            elif self.path == "/receipt-wrong-key":
                awarded["topics"][2] = "0x" + "00" * 32
            elif self.path == "/receipt-wrong-recipient":
                awarded["topics"][3] = "0x" + "00" * 32
            elif self.path == "/receipt-other-tx":
                transfer["transactionHash"] = "0x" + "00" * 32
            elif self.path == "/receipt-wrong-source":
                transfer["topics"][1] = transfer["topics"][2]
            elif self.path == "/receipt-wrong-amount":
                transfer["data"] = "0x" + "00" * 32
            result = json.dumps(reply).encode()
        if self.path == "/lost-response" and method == "eth_sendRawTransaction":
            return self.send_error(504)
        self.send_response(200)
        self.end_headers()
        self.wfile.write(result)

    def do_GET(self):
        if "Authorization" in self.headers:
            return self.send_error(401)
        root = "/api/v1/repos/jean/CF-Lab"
        if self.path == root:
            data = {"id": 7, "default_branch": "main"}
        elif self.path.startswith(root + "/pulls/"):
            n = int(self.path.split("/")[-1])
            data = {"number": n, "merged": n != 19, "user": {"id": 9},
                    "head": {"sha": ("d" if n == 20 else "a") * 40},
                    "base": {"ref": "main", "repo": {"id": 7}},
                    "merge_commit_sha": {18: "b", 21: "e"}.get(n, "c") * 40}
        elif self.path.startswith(root + "/git/commits/"):
            data = {"sha": self.path.split("/")[-1]}
        else:
            return self.send_error(404)
        self.send_response(200)
        self.end_headers()
        self.wfile.write(json.dumps(data).encode())

    def log_message(self, *args):
        pass

with HTTPServer(("127.0.0.1", 0), Fixture) as server:
    Path(sys.argv[1]).write_text("http://127.0.0.1:%d" % server.server_port)
    server.serve_forever()
PY
fixture=$!
go build -o "$LAB_DIR/worker" ./cmd/reward-worker
for _ in {1..50}; do
    [[ -s $LAB_DIR/url ]] && break
    sleep 0.1
done
export GITEA
GITEA=$(cat "$LAB_DIR/url")
check_round() {
    "$LAB_DIR/worker" > "$LAB_DIR/round" 2>&1 || { cat "$LAB_DIR/round"; exit 1; }
    grep -Fq "$decision $1" "$LAB_DIR/round" || { cat "$LAB_DIR/round"; exit 1; }
    [[ $(lab_sql -c "SELECT string_agg(status,',' ORDER BY pr_number) FROM reward_decisions") == "no_reward,${2:-merged},merging,merging" ]]
    [[ $(lab_sql -c 'SELECT count(*) FROM contributions') == 2 ]]
    [[ $(lab_sql -c 'SELECT count(*) FROM reward_attempts') == 0 ]]
    echo "PR 18: $1"
}

# A second process must leave every decision untouched while the session lock is held.
lab_sql <<'SQL'
SELECT pg_advisory_lock(44005,404);
\! "$LAB_DIR/worker" > "$LAB_DIR/busy" 2>&1
SQL
grep -q 'reward worker already running' "$LAB_DIR/busy"
[[ $(lab_sql -c 'SELECT count(*) FROM contributions') == 0 ]]

cast rpc anvil_mine 0x80 >/dev/null
lab_sql -c "UPDATE wallet_bindings SET revoked_at=now()"
check_round 'paused: recipient binding changed'
lab_sql -c "UPDATE wallet_bindings SET revoked_at=NULL"
lab_sql -c "UPDATE reward_decisions SET status='retry' WHERE decision_id='$decision'"
check_round 'paused: decision, binding or attempt history changed' retry
lab_sql -c "UPDATE reward_decisions SET status='merged' WHERE decision_id='$decision'"
send_to_token 'setRewardExecutor(address)' "$(cast address-zero)" >/dev/null
check_round 'paused: executor unavailable'
cast rpc anvil_mine 0x80 >/dev/null
send_to_token 'setRewardExecutor(address)' "$executor" >/dev/null
check_round 'paused: executor unavailable'
cast rpc anvil_mine 0x80 >/dev/null
lab_sql -c "UPDATE contributions SET merge_sha=repeat('f',40) WHERE decision_id='$decision'"
check_round 'paused: contribution mismatch'
lab_sql -c "UPDATE contributions SET merge_sha=repeat('b',40) WHERE decision_id='$decision'"
[[ $(cast call "$token" 'balanceOf(address)(uint256)' "$author") == 0 ]]
[[ $(cast nonce "$executor") == 0 ]]

# A different lock consuming this key must block PR 18 even while its own lock exists.
key=$(lab_sql -c "SELECT '0x'||encode(merge_key,'hex') FROM contributions WHERE decision_id='$decision'")
snapshot=$(cast rpc evm_snapshot | jq -r .)
other=$(cast keccak other-lock)
send_to_token 'reserveReward(bytes32,address,uint256)' "$other" "$author" 1 >/dev/null
cast send --unlocked --from "$executor" "$token" 'releaseReward(bytes32,bytes32)' "$other" "$key" >/dev/null
check_round 'paused: contribution already issued'
send_to_token 'cancelReward(bytes32)' "$lock" >/dev/null
check_round 'paused: lock mismatch'
send_to_token 'transferOwnership(address)' "$executor" >/dev/null
cast send --unlocked --from "$executor" "$token" 'acceptOwnership()' >/dev/null
check_round 'paused: executor is now the share owner'
cast rpc evm_revert "$snapshot" | jq -e '. == true' >/dev/null

# Force the decision update to fail after the signed attempt was inserted.
lab_sql -c "ALTER TABLE reward_decisions ADD CONSTRAINT fail_submission CHECK (status <> 'submitted')"
if "$LAB_DIR/worker" > "$LAB_DIR/round" 2>&1; then
    echo "Expected submission failure" >&2
    exit 1
fi
grep -q 'cannot store signed reward: .*fail_submission' "$LAB_DIR/round" || { cat "$LAB_DIR/round"; exit 1; }
[[ $(lab_sql -c 'SELECT count(*) FROM reward_attempts') == 0 ]]
[[ $(lab_sql -c "SELECT status FROM reward_decisions WHERE decision_id='$decision'") == merged ]]
[[ $(cast nonce "$executor") == 0 ]]
lab_sql -c 'ALTER TABLE reward_decisions DROP CONSTRAINT fail_submission'
echo "Failed status update rolled back the signed attempt"

"$LAB_DIR/worker" > "$LAB_DIR/round" 2>&1
stored_sql="SELECT tx_hash,'0x'||encode(signed_transaction,'hex') FROM reward_attempts
    JOIN reward_decisions USING(decision_id) WHERE decision_id='$decision'
    AND reward_attempts.status='submitted' AND reward_decisions.status='submitted'"
IFS='|' read -r tx_hash raw <<< "$(lab_sql -c "$stored_sql")"
grep -Fq "$decision stored $tx_hash" "$LAB_DIR/round" || { cat "$LAB_DIR/round"; exit 1; }
[[ $(cast keccak "$raw") == "$tx_hash" ]]
expected=$(cast calldata 'releaseReward(bytes32,bytes32)' "$lock" "$key")
cast decode-transaction "$raw" --json | jq -e --arg executor "$executor" --arg token "$token" --arg input "$expected" '
    .chainId == "0xabe5" and .nonce == "0x0" and .value == "0x0" and .input == $input and
    (.signer | ascii_downcase) == ($executor | ascii_downcase) and
    (.to | ascii_downcase) == ($token | ascii_downcase)' >/dev/null
[[ $(cast rpc eth_getTransactionByHash "$tx_hash") == null ]]
echo "Verified signed releaseReward transaction and hash"

# A pending signature prevents a second eligible PR from taking the same nonce.
second=22222222-2222-4222-8222-222222222222
second_hash=$(send_to_token 'reserveReward(bytes32,address,uint256)' "0x00000000000000000000000000000000${second//-/}" "$author" 50000000)
lab_sql -c "INSERT INTO reward_decisions(decision_id,project_id,pr_number,head_sha,reviewer_id,
    recipient_id,recipient,amount,reason,status,reserve_tx_hash)
    SELECT '$second',project_id,21,head_sha,reviewer_id,recipient_id,recipient,amount,reason,'merging','$second_hash'
    FROM reward_decisions WHERE decision_id='$decision'"
cast rpc anvil_mine 0x80 >/dev/null
check_resume() {
    "$LAB_DIR/worker" > "$LAB_DIR/round" 2>&1 || { cat "$LAB_DIR/round"; exit 1; }
    grep -Fq "$1" "$LAB_DIR/round" || { cat "$LAB_DIR/round"; exit 1; }
    [[ $(lab_sql -c "SELECT status FROM reward_decisions WHERE decision_id='$second'") == merged ]]
    [[ $(lab_sql -c 'SELECT count(*) FROM reward_attempts') == 1 ]]
    [[ $(lab_sql -c "$stored_sql") == "$tx_hash|$raw" ]]
    echo "PR 18: $1"
}

lab_sql -c "UPDATE wallet_bindings SET revoked_at=now()"
check_resume "$decision paused: recipient binding changed"
jq -er '.private_keys[3] | sub("^0x";"")' "$LAB_DIR/accounts" > "$LAB_DIR/other-key"
REWARD_KEY_FILE="$LAB_DIR/other-key" check_resume "$decision paused: stored signer or hash mismatch"
lab_sql -c "UPDATE wallet_bindings SET revoked_at=NULL"
lab_sql -c "UPDATE contributions SET merge_key=decode(repeat('00',32),'hex') WHERE decision_id='$decision'"
check_resume "$decision paused: stored call mismatch"
lab_sql -c "UPDATE contributions SET merge_key=decode(substr('$key',3),'hex') WHERE decision_id='$decision'"
lab_sql -c "UPDATE reward_decisions SET head_sha=repeat('f',40) WHERE decision_id='$decision'"
check_resume "$decision paused: review mismatch"
lab_sql -c "UPDATE reward_decisions SET head_sha=repeat('a',40) WHERE decision_id='$decision'"
snapshot=$(cast rpc evm_snapshot | jq -r .)
send_to_token 'setRewardExecutor(address)' "$(cast address-zero)" >/dev/null
check_resume "$decision paused: executor unavailable"
cast rpc evm_revert "$snapshot" | jq -e '. == true' >/dev/null
snapshot=$(cast rpc evm_snapshot | jq -r .)
cast rpc anvil_setNonce "$executor" 0x1 >/dev/null
check_resume "$decision paused: executor nonce changed"
cast rpc evm_revert "$snapshot" | jq -e '. == true' >/dev/null
ETH_RPC_URL="$GITEA/lookup-error" check_resume "$decision paused: 503"
[[ $(cast rpc eth_getTransactionByHash "$tx_hash") == null ]]
[[ $(cast nonce "$executor") == 0 ]]

check_receipt() {
    local code=0
    DECISION_ID="$decision" PGOPTIONS="-c default_transaction_read_only=on" \
        scripts/verify-reward-receipt.sh > "$LAB_DIR/receipt" 2>&1 || code=$?
    if [[ $code != "$1" ]] || ! grep -Fq "$2" "$LAB_DIR/receipt"; then
        cat "$LAB_DIR/receipt" >&2
        exit 1
    fi
    [[ $(lab_sql -c "$stored_sql") == "$tx_hash|$raw" ]]
    echo "Receipt check: $2"
}

# Lose the response after Anvil accepts the bytes. Restart while mining is paused.
snapshot=$(cast rpc evm_snapshot | jq -r .)
cast rpc evm_setAutomine false >/dev/null
ETH_RPC_URL="$GITEA/lost-response" check_resume "broadcast unconfirmed, check original hash $tx_hash"
cast rpc eth_getTransactionByHash "$tx_hash" | jq -e --arg hash "$tx_hash" '
    .hash == $hash and .blockNumber == null' >/dev/null
check_resume "$tx_hash already known"
check_receipt 2 "$tx_hash no receipt"
[[ $(cast call "$token" 'balanceOf(address)(uint256)' "$author") == 0 ]]

# A dropped transaction can only be resubmitted with its original signature.
cast rpc anvil_dropTransaction "$tx_hash" >/dev/null
[[ $(cast rpc eth_getTransactionByHash "$tx_hash") == null ]]
check_resume "broadcast $tx_hash"
lab_sql -c "UPDATE wallet_bindings SET revoked_at=now()"
check_resume "$tx_hash already known"
cast rpc evm_setAutomine true >/dev/null
cast rpc anvil_mine 0x80 >/dev/null
check_resume "$tx_hash receipt status 1"
check_receipt 0 "$tx_hash Awarded and Transfer match"
ETH_RPC_URL="$GITEA/receipt-other-contract" check_receipt 1 "receipt mismatch"
for fault in wrong-key wrong-recipient; do
    ETH_RPC_URL="$GITEA/receipt-$fault" check_receipt 1 "Awarded mismatch"
done
for fault in other-tx wrong-source wrong-amount; do
    ETH_RPC_URL="$GITEA/receipt-$fault" check_receipt 1 "Transfer mismatch"
done
check_resume "$tx_hash receipt status 1"
[[ $(cast nonce "$executor") == 1 ]]
[[ $(cast call "$token" 'balanceOf(address)(uint256)' "$author" | cut -d' ' -f1) == 50000000 ]]
echo "One payout observed across restarts, both database records remain submitted"
lab_sql -c "UPDATE wallet_bindings SET revoked_at=NULL"
cast rpc evm_revert "$snapshot" | jq -e '. == true' >/dev/null

# Replay the original bytes on the snapshot with permission revoked in flight.
send_to_token 'setRewardExecutor(address)' "$(cast address-zero)" >/dev/null
cast publish --async "$raw" >/dev/null
cast rpc anvil_mine 0x80 >/dev/null
check_resume "$tx_hash receipt status 0"
check_receipt 3 "$tx_hash revert observed"
[[ $(cast call "$token" 'balanceOf(address)(uint256)' "$author") == 0 ]]
send_to_token 'setRewardExecutor(address)' "$executor" >/dev/null
cast rpc anvil_mine 0x80 >/dev/null

# Simulate the receipt processor recording the revert and authorizing one retry.
lab_sql -c "UPDATE reward_attempts SET status='reverted';
    UPDATE reward_decisions SET status='retry' WHERE decision_id='$decision'"
"$LAB_DIR/worker" > "$LAB_DIR/round" 2>&1
grep -Fq "$decision stored " "$LAB_DIR/round" || { cat "$LAB_DIR/round"; exit 1; }
[[ $(lab_sql -c "SELECT count(*) FROM reward_attempts WHERE decision_id='$decision'") == 2 ]]
IFS='|' read -r tx_hash raw <<< "$(lab_sql -c "$stored_sql")"
check_receipt 2 "$tx_hash no receipt"
lab_sql -c "UPDATE reward_attempts SET status='reverted';
    UPDATE reward_decisions SET status='retry' WHERE decision_id='$decision'"
cast rpc anvil_setNonce "$executor" 0x2 >/dev/null
"$LAB_DIR/worker" > "$LAB_DIR/round" 2>&1
grep -Fq "$decision paused: decision, binding or attempt history changed" "$LAB_DIR/round"
grep -Fq "$second stored " "$LAB_DIR/round"
[[ $(lab_sql -c "SELECT count(*) FROM reward_attempts WHERE decision_id='$decision'") == 2 ]]
[[ $(cast nonce "$executor") == 2 ]]
echo "Only one retry allowed, next eligible PR can proceed"
