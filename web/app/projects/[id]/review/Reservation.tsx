import { encodeFunctionData, getAddress, padHex, parseAbi, type Address, type Hex } from "viem";
import { api, wallet } from "@/app/lib/client";
import type { Decision } from "./Reward";

export type Result = { decisionId: string; status: "reserving" | "merging"; needsReview: boolean };
export type RecordView = Decision & {
  decisionId: string;
  status: string;
  token: Address;
  recipient: string;
  canSign: boolean;
  txHash: Hex | "";
  merged: boolean;
};
export type Call = { from: Address; to: Address; data: Hex };

const rewardAbi = parseAbi(["function reserveReward(bytes32,address,uint256)"]);

export async function prepareLock(path: string, saved: RecordView) {
  const previous = localStorage.getItem("reserve:" + saved.decisionId);
  if (previous) throw Error("请先核对已有锁定交易 " + previous);

  const call = await api<Call>(path, { decisionId: saved.decisionId });
  const data = encodeFunctionData({
    abi: rewardAbi,
    functionName: "reserveReward",
    args: [
      padHex(("0x" + saved.decisionId.replaceAll("-", "")) as Hex, { size: 32 }),
      getAddress(saved.recipient),
      BigInt(saved.reward.amount),
    ],
  });
  if (getAddress(call.to) !== getAddress(saved.token) || call.data !== data) {
    throw Error("待签交易与原奖励决定不符。");
  }
  return call;
}

export async function signLock(call: Call, signal: AbortSignal) {
  const client = await wallet(call.from);
  signal.throwIfAborted();
  return client.sendTransaction({ to: call.to, data: call.data });
}

export async function recordLock(path: string, decisionId: string, txHash: Hex, signal: AbortSignal) {
  const key = "reserve:" + decisionId;
  // Keep the broadcast hash even if the reviewer switched PRs while the wallet was open.
  localStorage.setItem(key, txHash);
  for (let attempt = 0; attempt < 60; attempt++) {
    if (attempt > 0) await new Promise(resolve => setTimeout(resolve, 3000));
    signal.throwIfAborted();
    const result = await api<{ recorded: boolean }>(path, { decisionId, txHash });
    if (result.recorded) {
      localStorage.removeItem(key);
      return;
    }
  }
  throw Error("等待最终确认超时，请核对原交易。");
}

export async function continueMerge(pullPath: string, saved: RecordView) {
  const result = await api<Result>(pullPath + "/merge", {
    decisionId: saved.decisionId,
    headSha: saved.headSha,
    reward: saved.reward,
  });
  return result.needsReview ? "合并结果未知，请回查原 PR，勿重复提交。" : "已请求合并，等待核实。";
}
