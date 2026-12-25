"use client";
import History from "./history";
import { getAddress } from "viem";
import Order from "./order";
import { useParams } from "next/navigation";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { message } from "@/app/lib/client";
import { percentage, snapshot, units, timeText, type Snapshot } from "./read";

export default function FundingPage() {
  const { id } = useParams<{ id: string }>();
  return <Funding key={id} id={id} />;
}

function Funding({ id }: { id: string }) {
  const [s, set] = useState<Snapshot>();
  const [error, fail] = useState("");
  const [revision, reload] = useState(0);
  const refresh = () => reload((n) => n + 1);
  useEffect(() => {
    let seq = 0;
    const provider = window.ethereum;
    function load() {
      const request = ++seq;
      set(undefined);
      fail("");
      if (document.hidden) return;
      snapshot(id)
        .then(async (data) => {
          if (provider && data.wallet) {
            const [accounts, chain] = await Promise.all([
              provider.request({ method: "eth_accounts" }),
              provider.request({ method: "eth_chainId" }),
            ]);
            if (
              accounts.length &&
              (getAddress(accounts[0]) !== data.wallet ||
                Number(chain) !== data.chainId)
            )
              throw Error("请切回已绑定的钱包账户和 Aevum 44005，再刷新。");
          }
          return data;
        })
        .then(
          (data) => {
            if (seq === request) set(data);
          },
          (err) => {
            if (seq === request) fail(message(err));
          },
        );
    }
    load();
    window.addEventListener("focus", load);
    document.addEventListener("visibilitychange", load);
    provider?.on("accountsChanged", load);
    provider?.on("chainChanged", load);
    return () => {
      seq++;
      window.removeEventListener("focus", load);
      document.removeEventListener("visibilitychange", load);
      provider?.removeListener("accountsChanged", load);
      provider?.removeListener("chainChanged", load);
    };
  }, [id, revision]);
  return (
    <section className="mx-auto max-w-5xl px-5 py-10 sm:px-8">
      <div className="mb-8 flex flex-wrap items-center justify-between gap-3">
        <div>
          <p className="text-sm text-muted-foreground">
            Aevum 44005 · 仅限测试资产
          </p>
          <h1 className="mt-2 break-all text-3xl font-bold">
            {s?.symbol} 项目融资
          </h1>
        </div>
        <Button variant="ghost" className="border" onClick={refresh}>
          刷新数据
        </Button>
      </div>
      {error ? (
        <p role="alert">{error}</p>
      ) : !s ? (
        <p role="status">正在核对部署和轮次…</p>
      ) : (
        <>
          <div className="grid items-start gap-8 md:grid-cols-[1.15fr_1fr]">
            <div className="min-w-0">
              <div className="flex items-center justify-between">
                <h2 className="text-xl font-semibold">
                  {s.round ? "第 " + s.round + " 轮" : "融资进度"}
                </h2>
                <span className="rounded-full bg-muted px-3 py-1 text-sm">
                  {s.state}
                </span>
              </div>
              {s.cap > 0n && (
                <>
                  <p className="mt-6 text-4xl font-semibold">
                    {units(s.price)} <span className="text-base">U / 枚</span>
                  </p>
                  <div className="mt-6 flex justify-between gap-2 text-sm">
                    <span>
                      已认购 {units(s.cap - s.left)} / {units(s.cap)} 枚
                    </span>
                    <b>{percentage(s.cap - s.left, s.cap)}</b>
                  </div>
                  <progress
                    aria-label="认购进度"
                    className="my-3 h-2 w-full accent-foreground"
                    max={10000}
                    value={Number(((s.cap - s.left) * 10000n) / s.cap)}
                  />
                  <dl className="grid grid-cols-[auto_1fr] gap-3 break-all text-sm [&_dd]:text-right">
                    <dt>本轮剩余</dt>
                    <dd>{units(s.left)} 枚</dd>
                    <dt>满额估算</dt>
                    <dd>{units((s.cap * s.price + 999999n) / 1000000n)} U</dd>
                    <dt>截止时间</dt>
                    <dd>{timeText(s.closes)}</dd>
                  </dl>
                </>
              )}
              <div className="mt-6 border-t pt-5 text-sm">
                <p>
                  最终块 {String(s.block)} · 总供应 {units(s.supply)} 枚
                </p>
                <p className="my-2">
                  融资池剩余 {units(s.remaining)} 枚 · 可调拨 {units(s.free)} 枚
                </p>
                <p>金库余额 {units(s.cash)} U</p>
                <p className="mt-2">
                  我的持仓{" "}
                  {s.personal
                    ? units(s.personal.holding) + " 枚"
                    : "请先绑定钱包"}
                </p>
              </div>
              <details className="mt-6 break-all text-sm text-muted-foreground">
                <summary className="cursor-pointer">合约与部署凭证</summary>
                <p>份额 P · {s.token}</p>
                <p>金库 T · {s.treasury}</p>
                <p>结算 U · {s.asset}</p>
                <p>创建交易 · {s.deployment}</p>
                <p>制品版本 · {s.version}</p>
              </details>
            </div>
            <Order
              key={[s.userId, s.wallet, s.token, s.round].join(":")}
              s={s}
              refresh={refresh}
            />
          </div>
          <History s={s} />
        </>
      )}
    </section>
  );
}
