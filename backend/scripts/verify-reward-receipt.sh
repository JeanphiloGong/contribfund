#!/usr/bin/env bash
# Inspect the latest reward attempt without signing, broadcasting or settling it.
set -euo pipefail
: "${ETH_RPC_URL:?set the local chain endpoint}"

attempt=$(psql -XqAt -v ON_ERROR_STOP=1 "${LAB_DB:?use an isolated database}" \
    -v id="${DECISION_ID:?}" <<'SQL'
SELECT lower(t.tx_hash),lower(c.contract_address),'0x'||encode(uuid_send(d.decision_id),'hex'),
       '0x'||encode(f.merge_key,'hex'),d.recipient,d.amount
FROM reward_decisions d
JOIN contributions f USING(project_id,decision_id)
JOIN project_contracts c USING(project_id)
JOIN reward_attempts t USING(decision_id)
WHERE d.decision_id=:'id' AND c.chain_id=44005 AND c.status='deployed'
ORDER BY t.created_at DESC LIMIT 1;
SQL
)
if [[ -z $attempt ]]; then
    echo "No reward attempt for this decision on chain 44005." >&2
    exit 1
fi
IFS='|' read -r hash token decision key recipient amount <<< "$attempt"
if [[ $(cast chain-id) != 44005 ]]; then
    echo "Expected chain 44005." >&2
    exit 1
fi

# A single RPC lookup returns null immediately while the transaction is pending.
receipt=$(cast rpc eth_getTransactionReceipt "$hash")
if [[ $receipt == null ]]; then
    echo "$hash no receipt"
    exit 2
fi
status=$(jq -er --arg hash "$hash" --arg token "$token" '
    if .transactionHash != $hash or (.to | ascii_downcase) != $token
        or .blockHash == null or .blockNumber == null then error("receipt mismatch")
    else .status end' <<< "$receipt") || exit 1
case "$status" in
    0x0) echo "$hash revert observed"; exit 3 ;;
    0x1) ;;
    *) echo "Unknown receipt status." >&2; exit 1 ;;
esac

# Corporate mints the reward. Derive the expected topics from the original decision.
lock=$(cast to-uint256 "$decision")
wallet=$(cast to-uint256 "$recipient")
value=$(cast to-uint256 "$amount")
source=$(cast to-uint256 0)
awarded=$(cast sig-event 'Awarded(bytes32,bytes32,address,uint256)')
transfer=$(cast sig-event 'Transfer(address,address,uint256)')
jq -er --arg hash "$hash" --arg token "$token" --arg lock "$lock" --arg key "$key" \
    --arg wallet "$wallet" --arg value "$value" --arg source "$source" \
    --arg awarded "$awarded" --arg transfer "$transfer" '
    . as $r |
    [.logs[] | select(.removed != true and .transactionHash == $hash
        and .blockHash == $r.blockHash and .blockNumber == $r.blockNumber
        and (.address | ascii_downcase) == $token and .data == $value) | .topics] |
    if all(.[]; . != [$awarded,$lock,$key,$wallet]) then error("Awarded mismatch")
    elif all(.[]; . != [$transfer,$source,$wallet]) then error("Transfer mismatch")
    else "\($hash) Awarded and Transfer match in block \($r.blockNumber) \($r.blockHash)" end
' <<< "$receipt" || exit 1
