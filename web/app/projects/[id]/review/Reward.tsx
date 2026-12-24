import { useState, type FormEvent } from "react";
import { formatUnits, maxUint256, parseUnits } from "viem";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

export type Decision = { headSha: string; reward: { amount: string; reason: string } };

export function Reward({ sha }: { sha: string }) {
  const [positive, choose] = useState(false);
  const [decision, preview] = useState<Decision>();
  const [error, fail] = useState("");

  function prepare(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const data = new FormData(e.currentTarget);
    const reason = String(data.get("reason")).trim();
    const raw = positive ? String(data.get("amount")) : "0";
    if (!reason) return fail("请填写决定理由。");
    if (!/^[0-9]+(\.[0-9]{1,6})?$/.test(raw)) return fail("请输入有效的奖励份额，最多六位小数。");
    const amount = parseUnits(raw, 6);
    if (positive && amount === 0n) return fail("奖励份额必须大于零。如不发放，请选择不奖励。");
    if (amount > maxUint256) return fail("奖励份额超出合约支持的范围。");
    preview({ headSha: sha, reward: { amount: amount.toString(), reason } });
  }

  return (
    <section className="space-y-4">
      <form
        onSubmit={prepare}
        onChange={() => {
          preview(undefined);
          fail("");
        }}
      >
        <fieldset className="grid min-w-0 gap-4">
          <legend className="mb-2 text-lg font-semibold">贡献奖励</legend>
          <div className="flex flex-wrap gap-x-6 text-sm">
            <label className="flex min-h-11 items-center gap-2">
              <input type="radio" className="size-4 accent-foreground" name="choice" required onChange={() => choose(false)} />
              不奖励
            </label>
            <label className="flex min-h-11 items-center gap-2">
              <input type="radio" className="size-4 accent-foreground" name="choice" required onChange={() => choose(true)} />
              发放奖励
            </label>
          </div>
          {positive && (
            <label className="grid gap-2 text-sm font-medium">
              奖励份额（枚）
              <Input name="amount" inputMode="decimal" required placeholder="最多六位小数" className="sm:max-w-xs" />
            </label>
          )}
          <label className="grid gap-2 text-sm font-medium">
            决定理由
            <textarea name="reason" rows={3} required className="w-full rounded-xl border border-input bg-transparent p-3 font-normal" />
          </label>
          <Button type="submit" className="w-full sm:w-auto sm:justify-self-start">预览决定</Button>
        </fieldset>
      </form>
      {error && <p role="alert" className="break-words text-sm text-destructive">{error}</p>}
      {decision && (
        <div role="status" className="space-y-2 rounded-xl bg-muted p-4 text-sm">
          <p className="break-all font-semibold">
            预览 · {decision.reward.amount === "0" ? "不奖励" : formatUnits(BigInt(decision.reward.amount), 6) + " 枚"}
          </p>
          <p className="break-words whitespace-pre-wrap">{decision.reward.reason}</p>
          <p className="break-all font-mono text-muted-foreground">HEAD {decision.headSha}</p>
          <p className="break-all tabular-nums">最小单位 {decision.reward.amount}</p>
        </div>
      )}
    </section>
  );
}
