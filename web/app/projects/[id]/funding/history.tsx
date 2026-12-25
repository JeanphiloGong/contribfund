"use client";
import { useEffect, useState } from "react";
import { type Hash } from "viem";
import { api, message, reader } from "@/app/lib/client";
import { Button } from "@/components/ui/button";
import { timeText, units, type Snapshot } from "./read";

type Records = {
  project: Pick<
    Snapshot,
    "userId" | "wallet" | "projectId" | "deployment" | "version"
  >;
  from: string;
  through: string;
  more: boolean;
  rounds: {
    round: string;
    cap: string;
    price: string;
    closes: string;
    sold: string;
    raised: string;
    hash: Hash;
  }[];
  mine: {
    round: string;
    units: string;
    amount: string;
    block: string;
    hash: Hash;
    index: number;
  }[];
};
function Proof({ hash }: { hash: Hash }) {
  const [result, set] = useState("");
  async function check() {
    try {
      const receipt = await reader.getTransactionReceipt({ hash });
      const block = await reader.getBlock({ blockNumber: receipt.blockNumber });
      if (
        receipt.transactionHash !== hash ||
        receipt.status !== "success" ||
        block.hash !== receipt.blockHash
      )
        throw Error("回执不一致，请刷新核查。");
      set("成功 · 块 " + block.number + " · " + block.hash);
    } catch (e) {
      set(message(e));
    }
  }
  return (
    <details className="mt-2 break-all text-sm text-muted-foreground">
      <summary className="cursor-pointer">交易凭证</summary>
      <p>{hash}</p>
      <button className="underline" onClick={check}>
        核对链上回执
      </button>
      <p>{result}</p>
    </details>
  );
}

export default function History({ s }: { s: Snapshot }) {
  const [page, select] = useState(0);
  const [data, set] = useState<Records>();
  const [error, fail] = useState("");
  useEffect(() => {
    let live = true;
    set(undefined);
    fail("");
    api<Records>("/projects/" + s.projectId + "/funding/history?page=" + page)
      .then((r) => {
        const p = r.project;
        if (
          p.userId !== s.userId ||
          p.wallet?.toLowerCase() !== s.wallet?.toLowerCase() ||
          p.projectId !== s.projectId ||
          p.deployment !== s.deployment ||
          p.version !== s.version
        )
          throw Error("账户或合约已变化，请刷新。");
        if (live) set(r);
      })
      .catch((e) => {
        if (live) fail(message(e));
      });
    return () => {
      live = false;
    };
  }, [s, page]);
  return (
    <section className="mt-10 border-t pt-6">
      <h2 className="text-xl font-semibold">历史轮次</h2>
      {error ? (
        <p role="alert">{error}</p>
      ) : !data ? (
        <p role="status">正在读取认购记录…</p>
      ) : (
        <>
          <p className="my-3 break-all text-sm text-muted-foreground">
            本次部署 · 区块 {data.from}–{data.through} · {s.version}
          </p>
          {BigInt(data.through) < s.block && (
            <p role="status">
              历史尚未同步至持仓所在块，最新实收待核，请稍后刷新。
            </p>
          )}
          {!data.rounds.length && <p>本页暂无开轮记录</p>}
          {data.rounds.map((r) => (
            <article key={r.hash} className="border-b py-4">
              <b>
                第 {r.round} 轮 · 已售 {units(BigInt(r.sold))} /{" "}
                {units(BigInt(r.cap))} 枚
              </b>
              <p>
                实收 {units(BigInt(r.raised))} U · 单价 {units(BigInt(r.price))}{" "}
                U · 截止 {timeText(BigInt(r.closes))}
              </p>
              <Proof hash={r.hash} />
            </article>
          ))}
          <h2 className="mb-3 mt-8 text-xl font-semibold">我的认购</h2>
          {!s.wallet ? (
            <p>请先绑定钱包</p>
          ) : (
            !data.mine.length && <p>本页暂无已索引的个人认购</p>
          )}
          {data.mine.map((r) => (
            <article key={r.hash + ":" + r.index} className="border-b py-4">
              <b>
                第 {r.round} 轮 · 认购 {units(BigInt(r.units))} 枚 · 实付{" "}
                {units(BigInt(r.amount))} U
              </b>
              <p>
                区块 {r.block} · 日志 {r.index}
              </p>
              <Proof hash={r.hash} />
            </article>
          ))}
        </>
      )}
      <div className="mt-5 flex items-center justify-end gap-3 text-sm">
        <Button
          variant="ghost"
          disabled={!page}
          onClick={() => select(page - 1)}
        >
          上一页
        </Button>
        第 {page + 1} 页
        <Button
          variant="ghost"
          disabled={!data?.more}
          onClick={() => select(page + 1)}
        >
          下一页
        </Button>
      </div>
    </section>
  );
}
