"use client";
import Link from "next/link";
import { useParams } from "next/navigation";
import { useState, useEffect, useRef, type FormEvent } from "react";
import {
  getAddress,
  formatUnits,
  parseUnits,
  decodeFunctionData,
  BaseError,
  UserRejectedRequestError,
} from "viem";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { wallet, message, reader } from "@/app/lib/client";
import { abi } from "../share";
import { readPlan, labels, type Plan } from "./plan";

export default function Page() {
  const { id } = useParams<{ id: string }>();
  return <Allocation key={id} id={id} />;
}

function Allocation({ id }: { id: string }) {
  const [plan, setPlan] = useState<Plan>();
  const [error, fail] = useState("");
  const [busy, lock] = useState(false);
  const [attempt, reload] = useState(0);
  const generation = useRef(0);
  useEffect(() => {
    const provider = window.ethereum;
    function reset() {
      generation.current++;
      setPlan(undefined);
      fail("");
      if (!document.hidden) reload((n) => n + 1);
    }
    window.addEventListener("focus", reset);
    document.addEventListener("visibilitychange", reset);
    provider?.on("chainChanged", reset);
    provider?.on("accountsChanged", reset);
    return () => {
      generation.current++;
      window.removeEventListener("focus", reset);
      document.removeEventListener("visibilitychange", reset);
      provider?.removeListener("chainChanged", reset);
      provider?.removeListener("accountsChanged", reset);
    };
  }, []);
  useEffect(() => {
    if (busy || document.hidden) return;
    const current = ++generation.current;
    readPlan(id)
      .then((p) => {
        if (current === generation.current) setPlan(p);
      })
      .catch((err) => {
        if (current === generation.current) {
          setPlan(undefined);
          fail(message(err));
        }
      });
    return () => {
      generation.current++;
    };
  }, [attempt, busy, id]);

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (!plan || plan.waiting || plan.issued || busy) return;
    const form = new FormData(e.currentTarget);
    const issue = plan.values[0] > 0n;
    fail("");
    try {
      const amounts = issue ? plan.values : labels.map((k) => parseUnits(String(form.get(k)), 6));
      const [cap, initial, incentive, funding, unallocated] = amounts;
      if (
        !initial ||
        !incentive ||
        cap >= 1n << 208n ||
        initial + incentive + funding + unallocated !== cap
      )
        throw Error("请核对上限与分项合计，创始和激励额度须大于零。");
      if (issue && plan.founder !== plan.account) throw Error("创始地址与管理员不符，请核实。");
      const prompt = [
        issue ? "确认首次发行" : "冻结分配方案，确认后不可更改",
        plan.address,
        "创始地址 " + plan.account,
        ...labels.map((l, i) => l + " " + formatUnits(amounts[i], 6)),
      ].join("\n");
      if (!window.confirm(prompt)) return;
      lock(true);
      const client = await wallet(plan.account);
      const fresh = await readPlan(id);
      if (
        fresh.key !== plan.key ||
        fresh.account !== plan.account ||
        fresh.waiting ||
        fresh.issued ||
        fresh.founder !== plan.founder ||
        fresh.values.some((v, i) => v !== plan.values[i])
      )
        throw Error("账户或方案已变化，请重新核对。");
      const target = { address: plan.address, abi };
      localStorage.setItem(plan.key, "unknown");
      try {
        const hash = issue
          ? await client.writeContract({ ...target, functionName: "issueFounders" })
          : await client.writeContract({
              ...target,
              functionName: "configure",
              args: [{ cap, founder: plan.account, initial, incentive, funding, unallocated }],
            });
        localStorage.setItem(plan.key, hash);
      } catch (err) {
        if (err instanceof BaseError && err.walk((cause) => cause instanceof UserRejectedRequestError))
          localStorage.removeItem(plan.key);
        throw err;
      }
    } catch (err) {
      fail(message(err));
    } finally {
      lock(false);
    }
  }
  const issue = !!plan?.values[0];
  return (
    <section className="mx-auto max-w-2xl px-5 py-10">
      <Link className="text-sm text-muted-foreground underline" href={"/projects/" + id}>
        返回项目详情
      </Link>
      <h1 className="mb-4 mt-6 text-3xl font-bold">份额分配与首发</h1>
      {error && (
        <p className="break-words text-destructive" role="alert">
          {error}
        </p>
      )}
      {!plan && !error && <p role="status">{busy ? "等待钱包确认…" : "读取最终状态…"}</p>}
      {plan && (
        <>
          <p className="break-all text-sm text-muted-foreground">
            最终块 {String(plan.height)} · {plan.address}
          </p>
          {plan.pending && plan.pending !== "unknown" && (
            <code className="my-4 block break-all">{plan.pending}</code>
          )}
          {plan.reverted && <p role="alert">原交易已回滚，请核对后再提交。</p>}
          {plan.waiting ? (
            <div className="my-6 rounded-xl bg-muted p-5">
              <p role="status">{plan.waiting}</p>
              {plan.pending === "unknown" && (
                <form
                  className="mt-4 space-y-3"
                  onSubmit={async (e) => {
                    e.preventDefault();
                    const hash = String(new FormData(e.currentTarget).get("hash")) as `0x${string}`;
                    try {
                      const tx = await reader.getTransaction({ hash });
                      if (
                        getAddress(tx.from) !== plan.account ||
                        !tx.to ||
                        getAddress(tx.to) !== plan.address ||
                        !["configure", "issueFounders"].includes(
                          decodeFunctionData({ abi, data: tx.input }).functionName,
                        )
                      )
                        throw Error("交易不属于当前项目的配置或首发。");
                      localStorage.setItem(plan.key, hash);
                      reload((n) => n + 1);
                      fail("");
                    } catch (err) {
                      fail(message(err));
                    }
                  }}
                >
                  <label>
                    钱包记录中的原交易哈希
                    <Input name="hash" pattern="0x[a-fA-F0-9]{64}" required />
                  </label>
                  <Button>恢复交易</Button>
                </form>
              )}
            </div>
          ) : plan.issued ? (
            <p className="my-6 font-semibold" role="status">
              创始发行已最终确认
            </p>
          ) : (
            <form onSubmit={submit}>
              <p className="my-5 leading-7">
                {issue
                  ? "方案已最终确认。首次发行只发放创始额度。"
                  : "请核对五项额度，确认后无法修改。贡献激励池供合并后发行，补池须经表决。"}
              </p>
              <p className="break-all rounded-xl bg-muted p-4 text-sm">
                创始地址 {issue ? plan.founder : plan.account}
              </p>
              <fieldset disabled={busy} className="my-6 grid min-w-0 gap-4 sm:grid-cols-2">
                {labels.map((k, i) => (
                  <label key={k + issue} className="grid gap-2 text-sm font-medium">
                    {k}
                    <Input
                      required
                      name={k}
                      inputMode="decimal"
                      pattern="[0-9]+([.][0-9]{1,6})?"
                      readOnly={issue}
                      defaultValue={
                        issue
                          ? formatUnits(plan.values[i], 6)
                          : ["10000000", "3000000", "1000000", "1000000", "5000000"][i]
                      }
                    />
                  </label>
                ))}
              </fieldset>
              {!issue && (
                <Button type="reset" variant="ghost" disabled={busy} className="mb-3">
                  恢复默认方案
                </Button>
              )}
              <Button className="w-full" disabled={busy}>
                {busy ? "请核对钱包…" : issue ? "确认首次发行" : "确认方案"}
              </Button>
            </form>
          )}
        </>
      )}
      <Button
        variant="ghost"
        className="mt-4"
        disabled={busy}
        onClick={() => {
          fail("");
          setPlan(undefined);
          reload((n) => n + 1);
        }}
      >
        重新核验
      </Button>
    </section>
  );
}
