#!/usr/bin/env bash
# D.01 V3, isolated pre-merge decisions only. The operator checks that the
# review is obsolete, no merge was sent and the reservation signer has stopped.
set -euo pipefail

stop() {
    echo "$1" >&2
    exit 1
}

decision_sql() {
    psql -XqAt -v ON_ERROR_STOP=1 "${LAB_DB:?use an isolated database}" \
        -v id="${DECISION_ID:?}" -v head="${HEAD_SHA:?}" "$@"
}

case ${1:-} in
    unsigned)
        # A missing hash is insufficient. Only the signer can attest to this.
        [[ ${2:-} == --never-signed ]] || stop "Confirm no reservation was ever signed."
        closed=$(decision_sql <<'SQL'
UPDATE reward_decisions SET status='cancelled'
WHERE decision_id=:'id' AND head_sha=:'head' AND status='reserving'
  AND amount>0 AND reserve_tx_hash IS NULL
RETURNING decision_id;
SQL
)
        [[ -n $closed ]] || stop "No matching unsigned decision."
        echo "$closed cancelled"
        exit 0 ;;
    reverted|begin) expected=reserving ;;
    record|confirm) expected=cancelling ;;
    *) stop "Usage: cancel-reward.sh unsigned --never-signed | reverted | begin | record | confirm" ;;
esac

row=$(decision_sql -v expected="$expected" <<'SQL'
SELECT c.contract_address,'0x'||lpad(replace(d.decision_id::text,'-',''),64,'0'),
       d.recipient,d.amount,d.reserve_tx_hash,d.cancel_tx_hash
FROM reward_decisions d JOIN project_contracts c USING(project_id)
WHERE d.decision_id=:'id' AND d.head_sha=:'head' AND d.status=:'expected'
  AND d.amount>0 AND d.reserve_tx_hash IS NOT NULL
  AND c.chain_id=44005 AND c.status='deployed';
SQL
)
[[ -n $row ]] || stop "No matching positive decision in $expected."
IFS='|' read -r token lock recipient amount reserve cancel <<< "$row"
: "${ETH_RPC_URL:?use the isolated RPC endpoint}"
[[ $(cast chain-id) == 44005 ]] || stop "Expected chain 44005."

# Use the same finalized height for the receipt and reservation checks.
height=$(cast block finalized --field number)
check_receipt() {
    local block canonical
    receipt=$(cast receipt "$1" --async --json)
    block=$(jq -er '.blockNumber' <<< "$receipt")
    [[ $block =~ ^0x[[:xdigit:]]+$ ]] && (( block <= height )) || stop "Receipt is not final."
    canonical=$(cast block "$block" --field hash)
    jq -e --arg tx "$1" --arg token "${token,,}" --arg status "$2" --arg canonical "$canonical" '
        .transactionHash == $tx and (.to|ascii_downcase) == $token and
        .status == $status and .blockHash == $canonical
    ' <<< "$receipt" >/dev/null || stop "Receipt does not match the expected canonical transaction."
}

check_lock() {
    local at actual
    for at in "$height" latest; do
        actual=$(cast call "$token" 'reservations(bytes32)' "$lock" --block "$at")
        [[ $actual == "$1" ]] || stop "Reservation mismatch at $at. Keep the decision open."
    done
}

if [[ $expected == reserving ]]; then
    input=$(cast calldata 'reserveReward(bytes32,address,uint256)' "$lock" "$recipient" "$amount")
    [[ $(cast tx "$reserve" --json | jq -r .input) == "$input" ]] || stop "Wrong reservation."
fi

case $1 in
    reverted)
        check_receipt "$reserve" 0x0
        check_lock "$(cast abi-encode 'f(address,uint256,uint8)' "$(cast address-zero)" 0 0)"
        next=cancelled ;;
    begin)
        check_receipt "$reserve" 0x1
        check_lock "$(cast abi-encode 'f(address,uint256,uint8)' "$recipient" "$amount" 1)"
        next=cancelling ;;
    record)
        [[ -z $cancel ]] || stop "Track the existing cancellation $cancel."
        check_lock "$(cast abi-encode 'f(address,uint256,uint8)' "$recipient" "$amount" 1)"
        raw=$(<"${LAB_DIR:?}/cancel")
        hash=$(cast keccak "$raw")
        input=$(cast calldata 'cancelReward(bytes32)' "$lock")
        owner=$(cast call "$token" 'owner()(address)')
        cast decode-transaction "$raw" --json | jq -e --arg token "${token,,}" \
            --arg owner "${owner,,}" --arg input "$input" --arg hash "$hash" '
            .chainId == "0xabe5" and .value == "0x0" and .hash == $hash and
            (.to|ascii_downcase) == $token and (.signer|ascii_downcase) == $owner and .input == $input
        ' >/dev/null || stop "Wrong signed cancellation."
        saved=$(decision_sql -v hash="$hash" <<'SQL'
UPDATE reward_decisions SET cancel_tx_hash=:'hash'
WHERE decision_id=:'id' AND head_sha=:'head' AND status='cancelling' AND cancel_tx_hash IS NULL
RETURNING cancel_tx_hash;
SQL
)
        [[ $saved == "$hash" ]] || stop "Cancellation changed. Do not broadcast."
        echo "$saved"
        exit 0 ;;
    confirm)
        [[ -n $cancel ]] || stop "No cancellation hash recorded."
        check_receipt "$cancel" 0x1
        jq -e --arg token "${token,,}" --arg lock "$lock" \
            --arg event "$(cast keccak 'RewardCancelled(bytes32)')" '
            any(.logs[]; (.address|ascii_downcase) == $token and .topics == [$event,$lock])
        ' <<< "$receipt" >/dev/null || stop "Missing RewardCancelled for this decision."
        check_lock "$(cast abi-encode 'f(address,uint256,uint8)' "$recipient" "$amount" 3)"
        next=cancelled ;;
esac

# Compete with the merge request for the same row. Recheck the exact hashes
# observed before the RPC calls so stale observations cannot close a new state.
changed=$(decision_sql -v expected="$expected" -v next="$next" -v reserve="$reserve" -v cancel="$cancel" <<'SQL'
UPDATE reward_decisions SET status=:'next'
WHERE decision_id=:'id' AND head_sha=:'head' AND status=:'expected'
  AND amount>0 AND reserve_tx_hash=:'reserve'
  AND cancel_tx_hash IS NOT DISTINCT FROM NULLIF(:'cancel','')
RETURNING decision_id;
SQL
)
[[ -n $changed ]] || stop "Decision changed. Stop and recheck."
echo "$changed $next"
if [[ $next == cancelling ]]; then
    echo "TOKEN=$token LOCK=$lock"
fi
