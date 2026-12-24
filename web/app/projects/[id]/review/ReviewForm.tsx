import { useState, type FormEvent } from "react";
import { api, message } from "@/app/lib/client";
import { Button } from "@/components/ui/button";

export type Anchor = { path: string; side: "old" | "new"; line: number };

export function ReviewForm({ endpoint, sha, anchor, clear, busy, setBusy }: {
  endpoint: string;
  sha: string;
  anchor?: Anchor;
  clear: () => void;
  busy: boolean;
  setBusy: (value: boolean) => void;
}) {
  const [error, fail] = useState("");
  const [notice, report] = useState("");

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (busy) return;
    const form = e.currentTarget;
    const data = new FormData(form);
    const event = anchor ? "COMMENT" : String(data.get("event"));
    const body = String(data.get("body")).trim();
    report("");
    if (!body && event !== "APPROVED") {
      fail("请填写评审意见");
      return;
    }

    fail("");
    setBusy(true);
    try {
      const result = await api<{ id: number; state: string; commit_id: string }>(endpoint, {
        event, body, headSha: sha, ...anchor,
      });
      if (result.commit_id !== sha) throw new Error("评审回执的提交版本不符");
      report("评审 #" + result.id + " · " + result.state + " · " + sha);
      form.reset();
      clear();
    } catch (err) {
      if (err instanceof Error && err.message === "REVIEW_STALE") {
        fail("代码版本已变化，请保留意见并重新载入差异后再评审。");
      } else if (err instanceof Error && err.message === "SELF_REVIEW") {
        fail("不能批准自己的 PR 或要求自己修改，可以改为评论。");
      } else {
        fail("请先在 Gitea 核对评审记录和提交版本，避免重复提交。" + message(err));
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <form onSubmit={submit} className="space-y-3 border-t p-4 sm:p-5">
      <fieldset disabled={busy} className="grid min-w-0 gap-4">
        <legend className="mb-3 font-semibold">提交评审</legend>
        {anchor ? (
          <div className="flex flex-wrap items-center gap-2">
            <p role="status" className="min-w-0 break-all font-mono text-sm">
              {anchor.path} · {anchor.side === "old" ? "旧" : "新"} {anchor.line}
            </p>
            <Button type="button" variant="ghost" onClick={clear}>取消行定位</Button>
          </div>
        ) : (
          <label className="grid gap-2 text-sm font-medium">
            审核动作
            <select name="event" className="h-12 w-full min-w-0 rounded-xl border border-input bg-background px-3 font-normal">
              <option value="COMMENT">评论</option>
              <option value="REQUEST_CHANGES">要求修改</option>
              <option value="APPROVED">批准</option>
            </select>
          </label>
        )}
        <label className="grid gap-2 text-sm font-medium">
          评审意见
          <textarea name="body" rows={3} className="w-full rounded-xl border border-input bg-transparent p-3 font-normal" />
        </label>
        <Button type="submit" disabled={busy} className="w-full sm:w-auto sm:justify-self-start">
          {busy ? "正在提交…" : "提交评审"}
        </Button>
      </fieldset>
      {error && <p role="alert" className="break-words text-sm text-destructive">{error}</p>}
      <p role="status" className="break-all text-sm text-muted-foreground">{notice}</p>
    </form>
  );
}
