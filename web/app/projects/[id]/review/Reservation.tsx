import { BaseError, UserRejectedRequestError, decodeFunctionData, encodeFunctionData, getAddress, keccak256, toHex, padHex, parseAbi, type Address, type Hex } from "viem";
import { api, message, wallet } from "@/app/lib/client";
import type { Decision } from "./Reward";

export type Result = { decisionId: string; status: "reserving" | "merging"; needsReview: boolean };
export type RecordView = Decision & {
  decisionId: string;
  status: string;
  token: Address;
  recipient: string;
  autoMerge: boolean;
  signingStarted: boolean;
  signer: Address;
  target: Address;
  note: string;
  attempts: number;
  payoutHash: Hex | "";
  pendingHash: Hex | "";
  txHash: Hex | "";
};
type Call = { from: Address; to: Address; data: Hex };

const rewardAbi = parseAbi(["function reserveReward(bytes32,address,uint256)"]);

export async function signLock(path: string, saved: RecordView, signal: AbortSignal, report: (text: string) => void) {
  const key = "reserve:" + saved.decisionId;
  if (!saved.autoMerge || saved.status !== "reserving" || saved.signingStarted ||
      saved.pendingHash || saved.txHash || localStorage.getItem(key)) {
    throw Error("已有交易或授权已变更，请核对原决定。");
  }
  const call = await api<Call>(path, { decisionId: saved.decisionId });
  signal.throwIfAborted();
  if (getAddress(call.from) !== getAddress(saved.signer) || getAddress(call.to) !== getAddress(saved.target)) {
    throw Error("签名人或目标合约已变更，停止签名。");
  }
  const id = padHex(("0x" + saved.decisionId.replaceAll("-", "")) as Hex, { size: 32 });
  const recipient = getAddress(saved.recipient);
  const amount = BigInt(saved.reward.amount);
  if (getAddress(saved.target) === getAddress(saved.token)) {
    const data = encodeFunctionData({ abi: rewardAbi, functionName: "reserveReward", args: [id, recipient, amount] });
    if (call.data !== data) throw Error("待签交易与原奖励决定不符。");
    report("请在本人钱包核对签名账户、份额合约、收款人和数量。");
  } else {
    const { args: [ticket] } = decodeFunctionData({
      abi: parseAbi([
        "function confirm((bytes32 decision,bytes32 pr,bytes32 head,bytes32 member,uint256 version,address wallet,address recipient,uint256 amount,uint256 deadline),bytes)",
      ]),
      data: call.data,
    });
    if (
      ticket.decision !== id || ticket.head !== keccak256(toHex(saved.headSha)) ||
      ticket.wallet !== getAddress(saved.signer) || ticket.recipient !== recipient || ticket.amount !== amount
    ) throw Error("角色凭证与原奖励决定不符，停止签名。");
    report("请在本人钱包核对签名账户、策略合约、收款人和数量。");
  }
  const client = await wallet(call.from);
  signal.throwIfAborted();
  const txHash = await client.sendTransaction({ to: call.to, data: call.data });
  report("锁定交易已发送，后台正在核验 " + txHash);
  try {
    localStorage.setItem(key, txHash);
  } catch {
    // Still hand off the original hash if the browser cannot persist it.
  }
  await api(path, { decisionId: saved.decisionId, txHash });
}

export function actionError(err: unknown) {
  const rejected = err instanceof BaseError
    ? err.walk((cause) => cause instanceof UserRejectedRequestError)
    : err && typeof err === "object" && "code" in err && err.code === 4001;
  if (rejected) return "已取消钱包请求，请核对原决定和钱包活动，勿重复签名。";
  if (err instanceof Error) {
    switch (err.message) {
      case "REWARD_NOT_AUTHORIZED": return "当前账户无奖励权限，请核对本人钱包和项目权限。";
      case "REVIEW_STALE": return "审核版本已变化，请重新载入差异。";
      case "MERGE_BLOCKED": return "合并条件未满足，请检查 CI、审批和分支状态。";
      case "LOCK_REVERTED": return "锁定交易已回滚，请核对原交易，勿重复签名。";
      case "DECISION_EXISTS":
      case "DECISION_CHANGED": return "决定已变更，请核对最新进度。";
      case "RESERVE_SIMULATION_FAILED": return "锁定模拟失败，请核对奖励额度和合约状态。";
    }
  }
  return (err instanceof TypeError ? "网络连接中断。" : message(err)) + " 请核对原决定和钱包活动，勿重复提交。";
}
