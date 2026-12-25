"use client";
import { submit, type Ticket } from "./transaction";
import { message, reader } from "@/app/lib/client";
import { useEffect, useState, useRef } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { verify } from "./receipt";
import {
  BaseError,
  UserRejectedRequestError,
  formatEther,
  type Hash,
} from "viem";
import { maximum, quantity, cost } from "./quote";
import { type Snapshot, percentage, units, timeText } from "./read";

export default function Order({
  s,
  refresh,
}: {
  s: Snapshot;
  refresh: () => void;
}) {
  const key = [
    "cf:subscription",
    s.chainId,
    s.userId,
    s.wallet,
    s.projectId,
    s.token,
    s.deployment,
  ].join(":");
  const [ticket, record] = useState<Ticket | undefined>(
    () => JSON.parse(localStorage.getItem(key) ?? "null") ?? undefined,
  );
  const [state, show] = useState("");
  const [candidate, change] = useState("");
  const [warning, warn] = useState("");
  const [busy, lock] = useState(false);
  const sending = useRef(false);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const [input, edit] = useState("");
  const [windowMinutes, choose] = useState(10);
  const amount = ticket ? BigInt(ticket.amount) : quantity(input);
  const due = ticket ? BigInt(ticket.due) : cost(amount, s.price);
  const { personal: p } = s;
  const max = maximum(s.left, s.price, p?.balance);
  const end = s.now + BigInt(windowMinutes * 60);
  const deadline = ticket
    ? BigInt(ticket.deadline)
    : end < s.closes
      ? end
      : s.closes;
  const outdated =
    ticket &&
    (ticket.round !== String(s.round) ||
      ticket.price !== String(s.price) ||
      due !== cost(amount, s.price) ||
      deadline <= s.now);
  const settled = state === "settled";
  const active = ticket && state !== "approved";
  const verified =
    state === "settled" ||
    state === "replaced" ||
    state === "reverted" ||
    state === "approved";

  useEffect(() => {
    if (!ticket?.hash) return;
    const hash = ticket.hash;
    let live = true,
      timer: ReturnType<typeof setTimeout>;
    async function check() {
      try {
        const result = await verify(s, ticket!, hash);
        if (!live) return;
        show(result);
        warn("");
        if (result !== "pending" && result !== "confirming") {
          if (
            (result === "approved" || result === "settled") &&
            s.block <
              (await reader.getTransactionReceipt({ hash })).blockNumber &&
            live
          )
            refresh();
          return;
        }
      } catch (e) {
        if (live) warn("结果待核，请保留原交易。" + message(e));
      }
      if (live) timer = setTimeout(check, 3000);
    }
    void check();
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [s, ticket]);
  function save(next?: Ticket) {
    if (next) localStorage.setItem(key, JSON.stringify(next));
    else localStorage.removeItem(key);
    if (!mounted.current) {
      refresh();
      return;
    }
    record(next);
    show("");
    warn("");
    change("");
  }
  const reason =
    state === "approved" && p && p.allowance < due
      ? "授权已变化，请重新报价。"
      : outdated
        ? "原轮次或报价已失效，请重新报价。"
        : s.state !== "认购中"
          ? s.state
          : !amount
            ? "请输入正数，最多六位小数"
            : amount > s.left
              ? "超过本轮剩余额度"
              : !s.eligible
                ? "当前账户仅可查看报价"
                : !p
                  ? "请先绑定测试钱包"
                  : due > p.balance
                    ? "结算币余额不足"
                    : !p.gas
                      ? "网络费余额不足"
                      : "";
  const approval = !!p && p.allowance < due;
  async function send() {
    if (sending.current || reason || active) return;
    sending.current = true;
    lock(true);
    warn("");
    try {
      await submit(
        s,
        amount,
        deadline,
        (t) => {
          if (
            !t.hash &&
            (!mounted.current ||
              localStorage.getItem(key) !==
                (ticket ? JSON.stringify(ticket) : null))
          )
            throw Error("本项目有新交易，请刷新。");
          save(t);
        },
        ticket?.hash,
      );
    } catch (e) {
      if (
        e instanceof BaseError &&
        e.walk((err) => err instanceof UserRejectedRequestError) instanceof
          UserRejectedRequestError
      ) {
        save(ticket);
        warn("已拒绝钱包请求，没有发送本次交易。");
        return;
      }
      warn(message(e));
    } finally {
      lock(false);
      sending.current = false;
    }
  }
  async function recover() {
    if (!ticket || !/^0x[\da-fA-F]{64}$/.test(candidate)) return;
    lock(true);
    try {
      const hash = candidate.toLowerCase() as Hash;
      const result = await verify(s, ticket, hash);
      if (result === "pending" || result === "confirming")
        throw Error("请等待这笔交易最终确认。");
      save({ ...ticket, hash });
    } catch (e) {
      warn(message(e));
    } finally {
      lock(false);
    }
  }
  return (
    <section className="min-w-0 rounded-3xl border p-6">
      <h2 className="mb-5 text-xl font-semibold">认购份额</h2>
      <label className="grid gap-2 text-sm">
        数量（枚）
        <Input
          inputMode="decimal"
          maxLength={70}
          placeholder="0.00"
          value={ticket ? units(amount) : input}
          disabled={busy || !!ticket}
          onChange={(e) => edit(e.target.value)}
        />
      </label>
      <div className="mt-3 flex flex-wrap gap-2">
        {[25, 50, 75, 100].map((percent) => (
          <Button
            disabled={busy || !!ticket}
            key={percent}
            className="h-8 border px-3 text-xs"
            variant="ghost"
            onClick={() => edit(units((max * BigInt(percent)) / 100n))}
          >
            {percent === 100 ? "最大" : percent + "%"}
          </Button>
        ))}
      </div>
      {!ticket && (
        <label className="my-5 flex justify-between text-sm">
          报价有效期
          <select
            className="bg-background"
            disabled={busy || !!ticket}
            value={windowMinutes}
            onChange={(e) => choose(Number(e.target.value))}
          >
            {[5, 10, 20].map((n) => (
              <option key={n} value={n}>
                {n} 分钟
              </option>
            ))}
          </select>
        </label>
      )}
      <dl
        aria-live="polite"
        className="grid grid-cols-[auto_1fr] gap-3 break-all border-t pt-4 text-sm [&_dd]:text-right"
      >
        <dt>结算币余额</dt>
        <dd>{p ? units(p.balance) + " U" : "未绑定"}</dd>
        <dt>网络费余额</dt>
        <dd>{p ? formatEther(p.gas) + " tQDAY" : "—"}</dd>
        <dt>{settled ? "当前持股" : "预计持股"}</dt>
        <dd>
          {settled && p
            ? percentage(p.holding, s.outstanding)
            : p && amount && amount <= s.left
              ? percentage(p.holding + amount, s.outstanding + amount)
              : "—"}
        </dd>
        <dt>应付上限</dt>
        <dd className="font-bold">{amount ? units(due) + " U" : "—"}</dd>
        <dt>最晚成交</dt>
        <dd>{s.round ? timeText(deadline) : "—"}</dd>
      </dl>
      <p className="mt-4 text-xs text-muted-foreground">
        按每笔向上取整，网络费另付。预计比例只计本次发行。
      </p>
      {reason && !settled && (
        <p className="mt-3 text-sm" role="status">
          {reason}
        </p>
      )}
      <div className="mt-5 grid gap-3 break-all text-sm">
        <p>绑定钱包 · {s.wallet ?? "未绑定"}</p>
        <p>授权使用者 P · {s.token}</p>
        <p>已有授权 {p ? units(p.allowance) + " U" : "—"} · 认购后资金进入 T</p>
        <p className="text-muted-foreground">
          授权不会付款。取消认购仍保留授权，切勿直接向金库转账。
        </p>
        {!active && (
          <Button disabled={!!reason || busy} onClick={send}>
            {busy ? "等待钱包…" : approval ? "授权本次金额" : "确认认购"}
          </Button>
        )}
        {ticket && (
          <>
            <p>
              第 {ticket.round} 轮 · {units(amount)} 枚 · {units(due)} U
            </p>
            {ticket.authorization && <p>授权交易 {ticket.authorization}</p>}
            <p>
              {ticket.step === "approve" ? "授权" : "认购"}交易 ·{" "}
              {ticket.hash ?? "尚未取得哈希"}
            </p>
            <p role="status" className="font-semibold">
              {state === "settled"
                ? "认购已确认，本次到账 " + units(amount) + " 枚"
                : state === "approved"
                  ? "授权已确认，请复核后单独认购"
                  : state === "reverted"
                    ? "交易回滚，请核查剩余授权"
                    : state === "replaced"
                      ? "原交易已被替换或取消，未按原单执行"
                      : state === "confirming"
                        ? "已打包，等待最终确认"
                        : ticket.hash
                          ? "已广播，正在核验"
                          : "请先核对钱包交易记录，勿重复发送"}
            </p>
            {verified ? (
              <Button
                variant="ghost"
                className="border"
                onClick={() => {
                  save();
                  edit("");
                  refresh();
                }}
              >
                重新报价
              </Button>
            ) : (
              !busy && (
                <details>
                  <summary>找回钱包中的原交易或替换交易</summary>
                  <Input
                    aria-label="待核交易哈希"
                    value={candidate}
                    onChange={(e) => change(e.target.value)}
                    placeholder="0x…"
                  />
                  <Button variant="ghost" onClick={recover}>
                    核对交易
                  </Button>
                </details>
              )
            )}
          </>
        )}
        {warning && <p role="alert">{warning}</p>}
      </div>
    </section>
  );
}
