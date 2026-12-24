import { getAddress, type Hash } from "viem";
import { reader } from "@/app/lib/client";
import { abi, projectAccount } from "../share";

export const labels = ["授权上限", "创始额度", "贡献激励池", "融资额度", "未分配额度"];
export async function readPlan(id: string) {
  const { user, account, address } = await projectAccount(id);
  const key = ["issuance", 44005, user, address].join(":");
  const pending = localStorage.getItem(key);
  const final = await reader.getBlock({ blockTag: "finalized" });
  const read = { address, abi, blockNumber: final.number } as const;
  const [owner, founder, issued, values] = await Promise.all([
    reader.readContract({ ...read, functionName: "owner" }),
    reader.readContract({ ...read, functionName: "founder" }),
    reader.readContract({ ...read, functionName: "initialized" }),
    Promise.all(
      (
        ["maxSupply", "remainingFounder", "remainingRewards", "remainingFunding", "unallocated"] as const
      ).map((functionName) => reader.readContract({ ...read, functionName })),
    ),
  ]);
  if (getAddress(owner) !== account) throw Error("当前绑定地址没有份额管理权限。");
  let waiting = "",
    reverted = false;
  if (pending) {
    if (pending === "unknown") waiting = "钱包发送结果未知，请核对交易历史。";
    else {
      const receipt = await reader.getTransactionReceipt({ hash: pending as Hash }).catch((e) => {
        if (e.name === "TransactionReceiptNotFoundError") return null;
        throw e;
      });
      if (!receipt || receipt.blockNumber > final.number) waiting = "交易等待最终确认";
      else {
        const block = await reader.getBlock({ blockNumber: receipt.blockNumber });
        if (
          receipt.blockHash !== block.hash ||
          !receipt.to ||
          getAddress(receipt.to) !== address ||
          getAddress(receipt.from) !== account
        )
          throw Error("交易归属或规范块不符，停止操作。");
        reverted = receipt.status === "reverted";
        if (!reverted && values[0] === 0n) throw Error("回执与最终状态不符。");
      }
    }
  }
  const newest = await reader.getBlock({ blockTag: "latest" });
  if (newest.number > final.number) {
    for (const method of ["maxSupply", "initialized", "owner"] as const) {
      const latest = await reader.readContract({
        address,
        abi,
        blockNumber: newest.number,
        functionName: method,
      });
      if (latest !== { maxSupply: values[0], initialized: issued, owner }[method])
        waiting = "链上状态等待最终确认";
    }
  }
  if ((await reader.getBlock({ blockNumber: final.number })).hash !== final.hash)
    throw Error("规范块发生变化，请重查。");
  if (pending && !waiting && localStorage.getItem(key) === pending) localStorage.removeItem(key);
  return {
    address,
    account,
    key,
    founder,
    values,
    issued,
    waiting,
    pending,
    reverted,
    height: final.number,
  };
}
export type Plan = Awaited<ReturnType<typeof readPlan>>;
