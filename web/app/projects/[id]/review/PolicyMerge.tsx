import { useEffect, useState, type ComponentProps } from "react";
import { formatUnits, parseAbi, zeroAddress, type Address, type Hex } from "viem";
import { api, reader } from "@/app/lib/client";
import { Merge } from "./Merge";

type PolicyInfo = { policy: Address | ""; token: Address; member: Hex };
const abi = parseAbi([
  "function members(bytes32) view returns (address, bytes32, uint256)",
  "function limits(bytes32) view returns (uint256, uint256)",
  "function usage(bytes32, uint256) view returns (uint256, uint256)",
  "function projectLimit() view returns (uint256)",
  "function remainingRewards() view returns (uint256)",
  "function lockedRewards() view returns (uint256)",
]);

async function quota({ policy, token, member }: PolicyInfo) {
  if (!policy) return null;
  const block = await reader.getBlock();
  const rules = { abi, address: policy, blockNumber: block.number } as const;
  const share = { abi, address: token, blockNumber: block.number } as const;
  const [wallet, role] = await reader.readContract({ ...rules, functionName: "members", args: [member] });
  if (wallet === zeroAddress) throw Error("REWARD_NOT_AUTHORIZED");
  const [[single, cap], [locked, paid], limit, remaining, reserved] = await Promise.all([
    reader.readContract({ ...rules, functionName: "limits", args: [role] }),
    reader.readContract({ ...rules, functionName: "usage", args: [member, block.timestamp / 2592000n] }),
    reader.readContract({ ...rules, functionName: "projectLimit" }),
    reader.readContract({ ...share, functionName: "remainingRewards" }),
    reader.readContract({ ...share, functionName: "lockedRewards" }),
  ]);
  const per = single < limit ? single : limit;
  const rest = cap > locked + paid ? cap - locked - paid : 0n;
  const pool = remaining - reserved;
  const available = [per, rest, pool].reduce((a, b) => a < b ? a : b);
  return { per, paid, locked, rest, pool, available };
}

export function PolicyMerge(props: ComponentProps<typeof Merge>) {
  const positive = props.decision.reward.amount !== "0";
  const [amounts, setAmounts] = useState<Awaited<ReturnType<typeof quota>>>();
  const [error, fail] = useState("");
  useEffect(() => {
    setAmounts(undefined);
    fail("");
    if (!positive) return;
    let live = true;
    api<PolicyInfo>(props.pullPath + "/merge").then(quota).then((result) => {
      if (live) setAmounts(result);
    }).catch((err) => {
      if (live) fail(err instanceof Error && err.message === "REWARD_NOT_AUTHORIZED"
        ? "当前账户没有有效的奖励授权。" : "暂时无法核对奖励额度，请重新载入。");
    });
    return () => { live = false; };
  }, [props.pullPath, positive]);

  if (!positive || amounts === null) return <Merge {...props} />;
  if (error) return <p role="alert" className="text-sm text-destructive">{error}</p>;
  if (!amounts) return <p role="status" className="text-sm">正在读取维护者奖励额度…</p>;
  const amount = BigInt(props.decision.reward.amount);
  const exceeded = [
    amount > amounts.per && "单笔上限",
    amount > amounts.rest && "本人本期剩余额度",
    amount > amounts.pool && "项目可用奖励",
  ].filter(Boolean).join("、");
  const units = (value: bigint) => formatUnits(value, 6);
  return (
    <section className="space-y-3 break-words text-sm tabular-nums">
      <h4 className="font-semibold">本次最多可奖励 {units(amounts.available)} 枚</h4>
      <p>单笔上限 {units(amounts.per)} 枚 · 项目可用 {units(amounts.pool)} 枚</p>
      <p>本期已发 {units(amounts.paid)} 枚 · 已锁定 {units(amounts.locked)} 枚 · 剩余 {units(amounts.rest)} 枚</p>
      {exceeded ? <p role="alert" className="text-destructive">超出当前额度（{exceeded}），请调整金额。</p> : <Merge {...props} />}
    </section>
  );
}
