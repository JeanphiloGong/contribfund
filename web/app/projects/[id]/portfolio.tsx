"use client";
import { useEffect, useRef, useState } from "react";
import { formatUnits, type Address } from "viem";
import { reader, message } from "@/app/lib/client";
import { Button } from "@/components/ui/button";
import { abi, projectAccount } from "./share";

function ratio(n: bigint, d: bigint) {
  if (!d) return "暂无比例";
  const v = (n * 1000000n) / d;
  return String(v / 10000n) + "." + String(v % 10000n).padStart(4, "0") + "%";
}
export default function Portfolio({ id, token }: { id: string; token: Address }) {
  const [rows, set] = useState<Record<string, string>>();
  const [status, show] = useState("");
  const seq = useRef(0);
  useEffect(() => {
    const provider = window.ethereum;
    function reset() {
      seq.current++;
      set(undefined);
      show("账户或网络已变化，请重新读取。");
    }
    window.addEventListener("focus", reset);
    provider?.on("chainChanged", reset);
    provider?.on("accountsChanged", reset);
    return () => {
      seq.current++;
      window.removeEventListener("focus", reset);
      provider?.removeListener("chainChanged", reset);
      provider?.removeListener("accountsChanged", reset);
    };
  }, [token]);
  async function refresh() {
    const n = ++seq.current;
    set(undefined);
    show("读取中…");
    try {
      const { address, user, account } = await projectAccount(id);
      if (address !== token) throw Error("项目地址已变化，请刷新。");
      const block = await reader.getBlock({ blockTag: "finalized" });
      const read = { address, abi, blockNumber: block.number } as const;
      const treasury = await reader.readContract({ ...read, functionName: "treasury" });
      const asset = await reader.readContract({ ...read, functionName: "settlementToken" });
      const [supply, cap, issued, rewards, locked, funding, unallocated] = await Promise.all(
        (
          [
            "totalSupply",
            "maxSupply",
            "cumulativeIssued",
            "remainingRewards",
            "lockedRewards",
            "remainingFunding",
            "unallocated",
          ] as const
        ).map((functionName) => reader.readContract({ ...read, functionName })),
      );
      const [balance, held, cash] = await Promise.all([
        reader.readContract({ ...read, functionName: "balanceOf", args: [account] }),
        reader.readContract({ ...read, functionName: "balanceOf", args: [treasury] }),
        reader.readContract({ ...read, address: asset, functionName: "balanceOf", args: [treasury] }),
      ]);
      const current = await projectAccount(id);
      if (
        current.user !== user ||
        current.account !== account ||
        current.address !== address ||
        (await reader.getBlock({ blockNumber: block.number })).hash !== block.hash
      )
        throw Error("账户、项目或区块已变化，请重读。");
      if (n !== seq.current) return;
      const f = (v: bigint) => formatUnits(v, 6);
      set({
        最终块: String(block.number),
        绑定钱包: account,
        运营金库: treasury,
        "金库现金（U）": f(cash),
        我的份额: f(balance),
        在外份额: f(supply - held),
        当前总供应: f(supply),
        累计发行: f(issued),
        持有比例: ratio(balance, supply - held),
        按上限计算: ratio(balance, cap),
        "激励剩余（含锁）": f(rewards),
        已锁定: f(locked),
        可用激励: f(rewards - locked),
        融资剩余: f(funding),
        未分配: f(unallocated),
      });
      show("");
    } catch (err) {
      if (n === seq.current) show(message(err));
    }
  }
  return (
    <section className="mt-10 border-t pt-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-xl font-semibold">持仓与分配</h2>
        <Button variant="ghost" onClick={refresh}>
          读取余额
        </Button>
      </div>
      <p className="break-words text-sm text-muted-foreground" role="status">
        {status || (!rows ? "按平台绑定地址查询最终区块，无需签名。" : "")}
      </p>
      {rows && (
        <dl className="mt-3 divide-y text-sm">
          {Object.entries(rows).map(([label, value]) => (
            <div className="flex justify-between gap-4 py-3" key={label}>
              <dt className="shrink-0 text-muted-foreground">{label}</dt>
              <dd className="break-all text-right font-mono">{value}</dd>
            </div>
          ))}
        </dl>
      )}
    </section>
  );
}
