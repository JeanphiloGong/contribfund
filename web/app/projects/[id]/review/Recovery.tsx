import { useEffect, useRef, useState } from "react";
import { formatUnits } from "viem";
import { api } from "@/app/lib/client";
import { Button } from "@/components/ui/button";
import { Changes } from "./Changes";
import { actionError, signLock, type RecordView } from "./Reservation";
import type { Pull } from "./page";

const labels: Record<string, string> = {
  merging: "已进入合并流程，等待核实 Gitea 结果",
  merged: "贡献已登记，等待后台发放",
  no_reward: "贡献已登记，本次不奖励",
  submitted: "已保存发放交易，等待最终确认",
  confirmed: "奖励已确认到账",
  retry: "发放已回滚，等待复核",
  cancelling: "正在核实取消结果",
};

const notes: Record<string, string> = {
  REVIEW_STALE: "审核版本已变化，请核查原锁",
  MERGE_BLOCKED: "等待审批、CI 或分支条件恢复",
  CHAIN_UNAVAILABLE: "链上状态待核实",
  GITEA_UNAVAILABLE: "暂时无法核对 Gitea",
  WALLET_CHANGED: "钱包已变化，暂停合并",
  REWARD_NOT_AUTHORIZED: "权限已变化，暂停合并",
  LOCK_REVERTED: "锁定交易已回滚，请核查原决定",
  TRANSACTION_MISMATCH: "交易不匹配，请核查钱包活动",
  LOCK_NOT_CONFIRMED: "等待核对链上锁",
  WAIT_FINALITY: "等待锁定交易最终确认",
};

function progress(item: RecordView, current: boolean) {
  if (item.status === "retry" && item.attempts >= 2) return "已达重试上限，需要人工核查";
  if (item.status !== "reserving") return labels[item.status] ?? "等待核查";
  if (!item.autoMerge) {
    return item.note === "revoked" ? "已撤销自动合并，已发送的交易仍会核验" : "没有自动合并授权，请核查原决定";
  }
  if (!current) return "当前 PR 与原审核状态不符，已暂停签名";
  if (notes[item.note]) return notes[item.note];
  if (item.txHash) return "已锁定，正在复查合并条件";
  if (item.pendingHash) return "锁定交易确认中";
  if (item.signingStarted) return "已取得待签调用，正在核对链上记录，勿重复签名";
  return "等待本人签名";
}

export function Recovery({ base, pr }: { base: string; pr: Pull }) {
  const path = base + "/pulls/" + pr.number + "/reservation";
  const [item, setItem] = useState<RecordView | null>();
  const [error, fail] = useState("");
  const [operationError, setOperationError] = useState("");
  const [notice, report] = useState("");
  const [version, reload] = useState(0);
  const action = useRef<AbortController | null>(null);
  useEffect(() => () => action.current?.abort(), []);

  function refresh(problem = "") {
    setItem(undefined);
    setOperationError(problem);
    report("");
    reload((n) => n + 1);
  }

  const busy = !!notice;
  useEffect(() => {
    if (busy) return;
    let live = true;
    let timer: ReturnType<typeof setTimeout>;
    async function read() {
      let record: RecordView;
      try {
        record = await api<RecordView>(path);
      } catch (err) {
        if (!live) return;
        if (err instanceof Error && err.message === "DECISION_NOT_FOUND") {
          setItem(null);
          fail("");
          return;
        }
        setItem(undefined);
        if (err instanceof Error && err.message === "AUTHENTICATION_REQUIRED") {
          fail("登录已过期，请重新登录后查看进度。");
          return;
        }
        fail(err instanceof Error && err.message === "DECISION_EXISTS"
          ? "已有其他合并人处理此 PR。" : "暂时无法核实进度，正在重新查询。");
        timer = setTimeout(read, 5000);
        return;
      }
      if (!live) return;
      if (record.status !== "reserving" || !record.autoMerge || record.txHash || record.pendingHash) {
        setOperationError("");
      }
      setItem(record);
      fail("");
      const key = "reserve:" + record.decisionId;
      try {
        if (record.txHash) localStorage.removeItem(key);
        if (record.status === "reserving" && record.signingStarted && !record.pendingHash && !record.txHash) {
          const txHash = localStorage.getItem(key);
          if (txHash) await api(path, { decisionId: record.decisionId, txHash });
        }
      } catch {
        // The indexer can still find the original transaction without browser storage or a successful POST.
      }
      if (live && record.status !== "confirmed" && record.status !== "no_reward") {
        timer = setTimeout(read, 5000);
      }
    }
    void read();
    return () => { live = false; clearTimeout(timer); };
  }, [path, busy, version]);

  async function act(revoke: boolean) {
    if (!item || action.current) return;
    action.current = new AbortController();
    const { signal } = action.current;
    setOperationError("");
    report(revoke ? "正在撤销授权…" : "正在核对原决定…");
    let problem = "";
    try {
      if (revoke) await api(path, { decisionId: item.decisionId, revoke: true });
      else await signLock(path, item, signal, report);
    } catch (err) {
      problem = revoke ? "撤销结果待核实，请查看最新进度。" : actionError(err);
    } finally {
      if (!signal.aborted) {
        action.current = null;
        refresh(problem);
      }
    }
  }

  const current = pr.state === "open" && !pr.merged && pr.head.sha === item?.headSha && pr.base.ref === pr.base.repo.default_branch;
  const canAct = item?.status === "reserving" && item.autoMerge;
  const canSign = canAct && current && !item.signingStarted && !item.pendingHash && !item.txHash;
  return (
    <>
      {operationError && <p role="alert" className="break-words text-sm text-destructive">{operationError}</p>}
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      {item === undefined && !error && <p role="status">正在核对已有决定…</p>}
      {item && (
        <section aria-label="合并与奖励进度" className="space-y-4 rounded-2xl border p-4 text-sm sm:p-5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-lg font-semibold">合并与奖励进度</h3>
            <span className="font-semibold tabular-nums">{formatUnits(BigInt(item.reward.amount), 6)} 枚</span>
          </div>
          <p role="status" className="break-words rounded-xl bg-muted p-4">{notice || progress(item, current)}</p>
          <p className="break-words whitespace-pre-wrap">{item.reward.reason}</p>
          <dl className="grid gap-x-4 gap-y-1 sm:grid-cols-[auto_minmax(0,1fr)]">
            {[
              ["决定 ID", item.decisionId], ["审核 HEAD", item.headSha], ["收款人", item.recipient],
              ["锁定交易", item.txHash || item.pendingHash], ["发放交易", item.payoutHash],
              ["策略合约（签名目标）", item.target && item.target.toLowerCase() !== item.token.toLowerCase() ? item.target : ""],
              ["签名账户", canSign ? item.signer : ""], ["份额合约", canSign ? item.token : ""],
            ].map(([label, value]) => value && (
              <div key={label} className="contents">
                <dt className="text-muted-foreground">{label}</dt>
                <dd className="mb-2 select-all break-all font-mono sm:mb-0">{value}</dd>
              </div>
            ))}
          </dl>
          {canAct && (
            <>
              <div className="flex flex-wrap gap-2">
                {canSign && <Button type="button" disabled={busy} onClick={() => act(false)}>继续本人签名</Button>}
                <Button type="button" variant="ghost" disabled={busy} onClick={() => act(true)}>撤销自动合并</Button>
              </div>
              <p className="text-muted-foreground">撤销不会取消已发送的交易或释放奖励锁。</p>
            </>
          )}
        </section>
      )}
      <Changes base={base} pr={pr} refresh={item === null ? refresh : undefined} />
    </>
  );
}
