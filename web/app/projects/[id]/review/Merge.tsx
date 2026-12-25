import { useEffect, useRef, useState } from "react";
import { api } from "@/app/lib/client";
import { Button } from "@/components/ui/button";
import type { Decision } from "./Reward";
import { actionError, signLock, type RecordView, type Result } from "./Reservation";

export function Merge({ pullPath, decision, freeze, refresh }: {
  pullPath: string;
  decision: Decision;
  freeze: () => void;
  refresh: (error?: string) => void;
}) {
  const [notice, report] = useState("");
  const [saved, setSaved] = useState<RecordView>();
  const positive = decision.reward.amount !== "0";
  const operation = useRef<AbortController | null>(null);

  useEffect(() => () => operation.current?.abort(), []);

  async function submit() {
    if (operation.current) return;
    operation.current = new AbortController();
    const { signal } = operation.current;
    freeze();
    report("正在核对审核版本和合并条件…");
    let error = "";
    try {
      const result = await api<Result>(pullPath + "/merge", { ...decision, autoMerge: positive });
      if (signal.aborted || result.status === "merging") return;

      report("已登记奖励决定，正在准备待签交易…");
      const path = pullPath + "/reservation";
      const current = await api<RecordView>(path);
      if (signal.aborted) return;
      if (
        current.decisionId !== result.decisionId || current.headSha !== decision.headSha ||
        current.reward.amount !== decision.reward.amount || current.reward.reason !== decision.reward.reason
      ) {
        throw Error("DECISION_CHANGED");
      }
      setSaved(current);
      await signLock(path, current, signal, report);
    } catch (err) {
      error = actionError(err);
    } finally {
      if (!signal.aborted) refresh(error);
    }
  }

  return (
    <section className="space-y-3 border-t pt-4 text-sm">
      {positive && <p>确认后授权后台在锁定生效且审核仍有效时合并此版本。关闭页面后仍会继续，发起合并前可撤销授权。</p>}
      {!notice && (
        <Button type="button" onClick={submit} className="h-auto min-h-12 w-full py-3 sm:w-auto">
          {positive ? "确认奖励并合并" : "确认不奖励并合并"}
        </Button>
      )}
      <p role="status" className="break-all">{notice}</p>
      {saved && (
        <dl className="grid gap-1 rounded-xl bg-muted p-4">
          <dt className="text-muted-foreground">决定 ID</dt>
          <dd className="break-all font-mono">{saved.decisionId}</dd>
          <dt className="mt-2 text-muted-foreground">签名账户</dt>
          <dd className="break-all font-mono">{saved.signer}</dd>
          {saved.target.toLowerCase() !== saved.token.toLowerCase() && (
            <>
              <dt className="mt-2 text-muted-foreground">策略合约（签名目标）</dt>
              <dd className="break-all font-mono">{saved.target}</dd>
            </>
          )}
          <dt className="mt-2 text-muted-foreground">份额合约</dt>
          <dd className="break-all font-mono">{saved.token}</dd>
          <dt className="mt-2 text-muted-foreground">收款人</dt>
          <dd className="break-all font-mono">{saved.recipient}</dd>
        </dl>
      )}
    </section>
  );
}
