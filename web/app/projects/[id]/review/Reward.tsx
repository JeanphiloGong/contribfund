import { useState } from "react";
import { formatUnits, maxUint256, parseUnits } from "viem";
import { Input } from "@/components/ui/input";
import { PolicyMerge } from "./PolicyMerge";

export type Decision = { headSha: string; reward: { amount: string; reason: string } };

export function Reward({ sha, pullPath, refresh }: { sha: string; pullPath: string; refresh: (error?: string) => void }) {
  const [frozen, freeze] = useState(false);
  const [positive, choose] = useState<boolean>();
  const [raw, setAmount] = useState("");
  const [text, setReason] = useState("");
  const reason = text.trim();
  let error = "";
  let amount = 0n;
  if (positive && raw) {
    if (!/^[0-9]+(\.[0-9]{1,6})?$/.test(raw)) {
      error = "请输入有效的奖励份额，最多六位小数。";
    } else {
      amount = parseUnits(raw, 6);
      if (amount === 0n) error = "奖励份额必须大于零。如不发放，请选择不奖励。";
      if (amount > maxUint256) error = "奖励份额超出合约支持的范围。";
    }
  }
  if (!error && text && !reason) error = "请填写决定理由。";
  const decision: Decision | undefined = positive !== undefined && (!positive || raw) && reason && !error
    ? { headSha: sha, reward: { amount: amount.toString(), reason } }
    : undefined;

  return (
    <section className="space-y-4">
      <fieldset disabled={frozen} className="grid min-w-0 gap-4">
        <legend className="mb-2 text-lg font-semibold">贡献奖励</legend>
        <div className="flex flex-wrap gap-x-6 text-sm">
          <label className="flex min-h-11 items-center gap-2">
            <input
              type="radio"
              className="size-4 accent-foreground"
              name="choice"
              required
              checked={positive === false}
              onChange={() => {
                choose(false);
                setAmount("");
              }}
            />
            不奖励
          </label>
          <label className="flex min-h-11 items-center gap-2">
            <input
              type="radio"
              className="size-4 accent-foreground"
              name="choice"
              required
              checked={positive === true}
              onChange={() => choose(true)}
            />
            发放奖励
          </label>
        </div>
        {positive && (
          <label className="grid gap-2 text-sm font-medium">
            奖励份额（枚）
            <Input
              name="amount"
              inputMode="decimal"
              required
              value={raw}
              onChange={(e) => setAmount(e.target.value)}
              placeholder="最多六位小数"
              className="sm:max-w-xs"
            />
          </label>
        )}
        <label className="grid gap-2 text-sm font-medium">
          决定理由
          <textarea
            name="reason"
            rows={3}
            required
            value={text}
            onChange={(e) => setReason(e.target.value)}
            className="w-full rounded-xl border border-input bg-transparent p-3 font-normal"
          />
        </label>
      </fieldset>
      {error && <p role="alert" className="break-words text-sm text-destructive">{error}</p>}
      {decision && (
        <div role="status" className="space-y-2 rounded-xl bg-muted p-4 text-sm">
          <p className="break-all font-semibold">
            {positive ? "奖励 " + formatUnits(amount, 6) + " 枚" : "不奖励"}
          </p>
          <p className="break-words whitespace-pre-wrap">{decision.reward.reason}</p>
          <p className="break-all font-mono text-muted-foreground">HEAD {decision.headSha}</p>
          <p className="break-all tabular-nums">最小单位 {decision.reward.amount}</p>
        </div>
      )}
      {decision && <PolicyMerge pullPath={pullPath} decision={decision} refresh={refresh} freeze={() => freeze(true)} />}
    </section>
  );
}
