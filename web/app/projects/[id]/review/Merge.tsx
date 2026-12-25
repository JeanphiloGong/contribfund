import { useEffect, useRef, useState } from "react";
import { BaseError, UserRejectedRequestError, type Hex } from "viem";
import { api, message } from "@/app/lib/client";
import { Button } from "@/components/ui/button";
import type { Decision } from "./Reward";
import { continueMerge, prepareLock, recordLock, signLock, type Call, type RecordView, type Result } from "./Reservation";

export function Merge({ pullPath, decision, freeze }: {
  pullPath: string;
  decision: Decision;
  freeze: () => void;
}) {
  const [id, setId] = useState("");
  const [notice, report] = useState("");
  const [error, fail] = useState("");
  const [call, setCall] = useState<Call & { recipient: string }>();
  const [hash, setHash] = useState<Hex>();
  const operation = useRef<AbortController | null>(null);

  useEffect(() => () => operation.current?.abort(), []);

  async function submit() {
    if (operation.current) return;
    operation.current = new AbortController();
    const { signal } = operation.current;
    freeze();
    report("正在核对审核版本和合并条件…");
    try {
      const result = await api<Result>(pullPath + "/merge", decision);
      if (signal.aborted) return;
      setId(result.decisionId);
      if (result.status === "merging") {
        report(result.needsReview ? "合并结果未知，请回查原 PR，勿重复提交。" : "已请求合并，等待核实。");
        return;
      }

      report("已登记奖励决定，正在准备待签交易…");
      const path = pullPath + "/reservation";
      const saved = await api<RecordView>(path);
      if (signal.aborted) return;
      if (
        saved.decisionId !== result.decisionId || saved.status !== "reserving" || saved.txHash ||
        saved.headSha !== decision.headSha || saved.reward.amount !== decision.reward.amount ||
        saved.reward.reason !== decision.reward.reason
      ) {
        fail("奖励决定或交易状态已变化，请核对原决定，勿重复提交。");
        return;
      }
      if (!saved.canSign) {
        fail("当前账户无奖励权限，请核对本人钱包和项目权限。");
        return;
      }

      const prepared = await prepareLock(path, saved);
      if (signal.aborted) return;
      setCall({ ...prepared, recipient: saved.recipient });
      report("请在本人钱包核对网络、份额合约、收款人和数量。");
      const txHash = await signLock(prepared, signal);
      setHash(txHash);
      report("锁定交易已发送，正在等待最终确认…");
      await recordLock(path, saved.decisionId, txHash, signal);
      if (signal.aborted) return;
      report("锁定已核验，正在复查合并条件…");
      report(await continueMerge(pullPath, saved));
    } catch (err) {
      if (signal.aborted) return;
      const rejected = err instanceof BaseError
        ? err.walk((cause) => cause instanceof UserRejectedRequestError)
        : err && typeof err === "object" && "code" in err && err.code === 4001;
      if (rejected) {
        fail("已取消钱包请求，请先核对原决定和钱包活动，勿重复签名。");
      } else if (err instanceof Error && err.message === "REWARD_NOT_AUTHORIZED") {
        fail("当前账户无奖励权限，请核对本人钱包和项目权限。");
      } else if (err instanceof Error && err.message === "REVIEW_STALE") {
        fail("审核版本已变化，请核对原决定并重新载入差异。");
      } else if (err instanceof Error && err.message === "MERGE_BLOCKED") {
        fail("合并条件未满足，请重新检查 CI、审批和分支状态。");
      } else if (err instanceof Error && err.message === "LOCK_REVERTED") {
        fail("锁定交易已回滚，合并已停止。请核对原交易，勿重复签名。");
      } else if (err instanceof Error && err.message === "DECISION_EXISTS") {
        fail("该 PR 已有奖励决定，请核对原决定，勿重复提交。");
      } else {
        const detail = err instanceof TypeError ? "网络连接中断。" : message(err);
        fail(detail + " 请核对原决定和 PR 状态，勿重复提交。");
      }
    }
  }

  return (
    <section className="space-y-3 border-t pt-4 text-sm">
      {!notice && !error && (
        <Button type="button" onClick={submit} className="h-auto min-h-12 w-full py-3 sm:w-auto">
          {decision.reward.amount === "0" ? "确认不奖励并合并" : "确认奖励并合并"}
        </Button>
      )}
      {id && <p>决定 ID <code className="select-all break-all">{id}</code></p>}
      {hash && <p>锁定交易 <code className="select-all break-all">{hash}</code></p>}
      <p role="status" className="break-all">{!error && notice}</p>
      {call && (
        <dl className="grid gap-1 rounded-xl bg-muted p-4">
          <dt className="text-muted-foreground">签名账户</dt>
          <dd className="break-all font-mono">{call.from}</dd>
          <dt className="mt-2 text-muted-foreground">份额合约</dt>
          <dd className="break-all font-mono">{call.to}</dd>
          <dt className="mt-2 text-muted-foreground">收款人</dt>
          <dd className="break-all font-mono">{call.recipient}</dd>
        </dl>
      )}
      {error && <p role="alert" className="break-all text-destructive">{error}</p>}
    </section>
  );
}
