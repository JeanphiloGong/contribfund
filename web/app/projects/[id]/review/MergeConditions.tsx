import { useEffect, useState, type ReactNode } from "react";
import { api, message } from "@/app/lib/client";
import { Button } from "@/components/ui/button";

const ciStates = {
  not_required: "未要求",
  passed: "通过",
  waiting: "等待结果",
  failed: "失败",
  unknown: "请到 Gitea 核查",
};

type Conditions = {
  ready: boolean;
  checks: {
    headSha: string;
    mergeable: boolean;
    canMerge: boolean;
    ci: keyof typeof ciStates;
    approvals: number;
    requiredApprovals: number;
  };
};

export function MergeConditions({ path, sha, children }: { path: string; sha: string; children: ReactNode }) {
  const [result, setResult] = useState<Conditions>();
  const [error, fail] = useState("");
  const [version, refresh] = useState(0);
  const busy = !result && !error;

  useEffect(() => {
    let live = true;
    async function check() {
      const data = await api<Conditions>(path + "?" + new URLSearchParams({ headSha: sha }));
      if (!live) return;
      if (data.checks.headSha !== sha) throw new Error("REVIEW_STALE");
      setResult(data);
    }
    void check().catch((err) => {
      if (!live) return;
      fail(err instanceof Error && err.message === "REVIEW_STALE"
        ? "审核版本已失效，请重新载入并核对差异。"
        : "无法读取合并条件，请重新检查。" + message(err));
    });
    return () => { live = false; };
  }, [path, sha, version]);

  const checks = result?.checks;
  return (
    <section className="mt-6 space-y-4 rounded-2xl border p-4 sm:p-5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-lg font-semibold">合并条件</h3>
        <Button
          type="button"
          variant="ghost"
          className="px-3 text-sm"
          disabled={busy}
          onClick={() => {
            setResult(undefined);
            fail("");
            refresh((n) => n + 1);
          }}
        >
          重新检查合并条件
        </Button>
      </div>
      <div role="status" className="space-y-2 rounded-xl bg-muted p-4 text-sm">
        {busy && "正在核对 Gitea…"}
        {checks && (
          <>
            <p>{checks.mergeable ? "冲突检查通过" : "暂不可合并，请核对冲突、检查进度或草稿状态"}</p>
            <p>
              {checks.canMerge ? "有合并权限" : "缺少合并权限"} · CI {ciStates[checks.ci]} · 审批 {checks.approvals}/{checks.requiredApprovals}
            </p>
            <p>{result.ready ? "可以预览奖励决定，合并时将再次核对。" : "合并条件尚未满足，仍可提交评审。"}</p>
          </>
        )}
        {error && <p role="alert" className="break-words text-destructive">{error}</p>}
      </div>
      <fieldset disabled={!result?.ready} className="min-w-0">
        <legend className="sr-only">奖励决定</legend>
        {children}
      </fieldset>
    </section>
  );
}
