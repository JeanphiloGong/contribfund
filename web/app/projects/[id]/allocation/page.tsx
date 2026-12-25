"use client";
import Link from "next/link";
import { useParams } from "next/navigation";
import { useEffect, useState, type FormEvent } from "react";
import { formatUnits, parseUnits } from "viem";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { wallet, message, reader } from "@/app/lib/client";
import { abi, projectAccount } from "../share";
import { readPlan, pools, type Plan } from "./plan";

const units = (n: bigint) => formatUnits(n, 6);
const date = (n: bigint) => new Date(Number(n) * 1000).toLocaleString();

export default function Page() {
  const { id } = useParams<{ id: string }>();
  return <Allocation key={id} id={id} />;
}

function Allocation({ id }: { id: string }) {
  const [plan, set] = useState<Plan>();
  const [error, fail] = useState("");
  const [refresh, reload] = useState(0);
  const [busy, lock] = useState(false);
  const [status, show] = useState("");

  useEffect(() => {
    let live = true;
    set(undefined);
    fail("");
    readPlan(id).then(p => { if (live) set(p) }, e => { if (live) fail(message(e)) });
    const reset = () => { set(undefined); reload(n => n + 1) };
    window.addEventListener("focus", reset);
    return () => { live = false; window.removeEventListener("focus", reset) };
  }, [id, refresh]);

  async function send(action: "propose" | "yes" | "no" | "execute", proposal = 0n, form?: FormData) {
    if (!plan || busy) return;
    lock(true);
    show("");
    try {
      const current = await projectAccount(id);
      if (current.address !== plan.address || current.account !== plan.account || current.user !== plan.user)
        throw Error("项目或账户已变化，请刷新。");
      const client = await wallet(plan.account);
      const target = { address: plan.address, abi };
      let hash;
      if (action === "propose" && form) {
        const source = Number(form.get("source")), targetPool = Number(form.get("target"));
        const amount = parseUnits(String(form.get("amount")), 6);
        const purpose = String(form.get("purpose")).trim();
        if (source === targetPool || amount <= 0n || amount > plan.balances[source] || !purpose)
          throw Error("请选择不同的额度池，核对可用量和用途。");
        hash = await client.writeContract({ ...target, functionName: "proposeChange", args: [source, targetPool, amount, purpose] });
      } else if (action === "execute") {
        hash = await client.writeContract({ ...target, functionName: "executeChange", args: [proposal] });
      } else {
        hash = await client.writeContract({ ...target, functionName: "voteChange", args: [proposal, action === "yes"] });
      }
      show("等待回执 " + hash);
      const receipt = await reader.waitForTransactionReceipt({ hash });
      show((receipt.status === "success" ? "已上链 " : "已回滚 ") + hash);
      reload(n => n + 1);
    } catch (e) {
      show(prev => prev + " " + message(e));
    } finally {
      lock(false);
    }
  }

  function propose(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    void send("propose", 0n, new FormData(e.currentTarget));
  }

  return (
    <section className="mx-auto max-w-2xl space-y-6 break-all px-5 py-10">
      <Link href={"/projects/" + id}>返回项目</Link>
      <h1 className="text-3xl font-bold">额度调整与投票</h1>
      <p>按提案前一区块的在外份额计票。投票一天，至少三分之二赞成后再等一天执行。调拨不改变总上限和已发行余额。</p>
      <Button variant="ghost" disabled={busy} onClick={() => reload(n => n + 1)}>刷新链上状态</Button>
      <p role="status">{status}</p>
      {error && <p role="alert">{error}</p>}
      {plan && <>
        <p className="text-sm text-muted-foreground">合约 {plan.address}<br/>绑定钱包 {plan.account}</p>
        <dl className="grid gap-3 rounded-2xl bg-muted p-5">
          {pools.map((label, i) => <div key={label} className="flex justify-between">
            <dt>{label} · 可调出</dt><dd>{units(plan.balances[i])} 枚</dd>
          </div>)}
        </dl>
        {plan.isOwner && <form onSubmit={propose}>
          <fieldset disabled={busy} className="grid gap-3">
            <legend className="mb-3 text-xl font-semibold">发起提案</legend>
            {["source", "target"].map((field, i) =>
              <label key={field}>{i ? "调入" : "调出"}
                <select className="ml-4 rounded-lg border bg-background p-2" name={field} defaultValue={i}>
                  {pools.map((label, n) => <option key={label} value={n}>{label}</option>)}
                </select>
              </label>)}
            <Input required name="amount" aria-label="数量" placeholder="份额数量" pattern="[0-9]+([.][0-9]{1,6})?" />
            <Input required name="purpose" aria-label="用途" placeholder="公开用途" />
            <Button>提交提案</Button>
          </fieldset>
        </form>}
        <h2 className="text-xl font-semibold">提案记录</h2>
        {!plan.changes.length && <p>还没有提案。</p>}
        {plan.changes.map(p => <article className="space-y-2 border-t pt-4" key={String(p.id)}>
          <h3>#{String(p.id)} · {pools[p.source]} → {pools[p.target]} · {units(p.amount)} 枚</h3>
          <p>{p.purpose}</p>
          <p>登记块 {p.height} · 赞成 {units(p.yes)} / 在外 {units(p.supply)} · 我的票权 {units(p.weight)}</p>
          {p.executed ? <p>已执行</p> : plan.now < p.closes ? <>
            <p>截止时间 {date(p.closes)}</p>
            {p.voted ? <p>已投票</p> : p.weight > 0n && <div className="flex gap-2">
              <Button disabled={busy} onClick={() => send("yes",p.id)}>赞成</Button>
              <Button disabled={busy} variant="ghost" onClick={() => send("no",p.id)}>反对</Button>
            </div>}
          </> : p.yes * 3n < p.supply * 2n ? <p>未通过</p> : plan.now < p.closes + 86400n ?
            <p>可执行时间 {date(p.closes + 86400n)}</p> :
            <Button disabled={busy} onClick={() => send("execute",p.id)}>执行调拨</Button>}
        </article>)}
      </>}
    </section>
  );
}
