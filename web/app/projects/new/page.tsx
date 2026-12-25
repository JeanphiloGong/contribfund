"use client";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState, useRef, type FormEvent } from "react";
import { FolderGit2, ArrowRight } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {parseUnits, type Address} from "viem";
import { api, message, wallet, type Me } from "@/app/lib/client";

const defaults = { cap: "10000000", initial: "3000000", incentive: "1000000", funding: "1000000", unallocated: "5000000" };
const fields = [
  ["cap", "发行上限"], ["initial", "创始份额"], ["incentive", "贡献激励池"],
  ["funding", "融资额度"], ["unallocated", "未分配额度"],
] as const;

export default function NewProject() {
  const [me, setMe] = useState<Me | null>();
  const [error, fail] = useState("");
  const [checking, setChecking] = useState(true);
  useEffect(() => {
    let seq = 0;
    async function refresh() {
      const n = ++seq;
      try {
        const user = await api<Me>("/me");
        if (seq === n) {
          setMe(user);
          fail("");
        }
      } catch (err) {
        if (seq !== n) return;
        if (err instanceof Error && err.message === "AUTHENTICATION_REQUIRED") {
          setMe(null);
          fail("");
        } else {
          setMe(undefined);
          fail(message(err));
        }
      } finally {
        if (seq === n) setChecking(false);
      }
    }
    function visibility() {
      if (document.hidden) {
        seq++;
        setChecking(true);
      } else {
        void refresh();
      }
    }
    void refresh();
    window.addEventListener("focus", refresh);
    document.addEventListener("visibilitychange", visibility);
    return () => {
      seq++;
      window.removeEventListener("focus", refresh);
      document.removeEventListener("visibilitychange", visibility);
    };
  }, []);
  return (
    <section className="mx-auto max-w-2xl px-5 py-10 sm:py-16">
      <div className="mb-4 flex items-center gap-2 text-sm text-muted-foreground">
        <FolderGit2 size={18} /> Aevum 测试网 · 44005
      </div>
      <h1 className="mb-3 text-3xl font-bold">创建项目</h1>
      <p className="mb-8 leading-7 text-muted-foreground">
        确认初始分配后，平台自动建仓并支付部署费用。合约和金库创建成功时，创始份额直接发到绑定钱包。
      </p>
      {error && (
        <div role="alert">
          {error} <Button onClick={() => location.reload()}>重新加载</Button>
        </div>
      )}
      {checking && !me && <p role="status">读取账户中…</p>}
      {me === null && (
        <Button asChild>
          <a href="/api/v1/auth/gitea/start?returnTo=%2Fprojects%2Fnew">使用 Gitea 登录</a>
        </Button>
      )}
      {me && !me.walletBinding && (
        <Button asChild>
          <Link href="/settings/wallet">先绑定测试网钱包</Link>
        </Button>
      )}
      {me?.walletBinding && (
        <div hidden={checking}>
          <Create
            key={me.user.userId + me.walletBinding.walletAddress}
            user={me.user}
            owner={me.walletBinding.walletAddress}
          />
        </div>
      )}
    </section>
  );
}

function Create({ user, owner }: { user: Me["user"]; owner: Address }) {
  const router = useRouter();
  const storageKey = "contribfund:create:" + user.userId + ":" + owner;
  const [saved] = useState(() => JSON.parse(sessionStorage.getItem(storageKey) ?? "null")?.draft);
  const [name, setName] = useState<string>(saved?.name ?? "");
  const [description, setDescription] = useState<string>(saved?.description ?? "");
  const [plan, setPlan] = useState<typeof defaults>(saved?.plan ?? defaults);
  const restored = saved && name === saved.name && description === saved.description &&
    fields.every(([field]) => plan[field] === saved.plan?.[field]);
  const amounts = fields.map(([field]) => /^(0|[1-9][0-9]*)(\.[0-9]{1,6})?$/.test(plan[field])
    ? parseUnits(plan[field], 6) : -1n);
  const [cap, initial, incentive, funding, unallocated] = amounts;
  const valid = amounts.every(n => n >= 0n) && cap < 1n << 208n && initial > 0n && incentive > 0n &&
    initial + incentive + funding + unallocated === cap;
  const [error, fail] = useState("");
  const [busy, lock] = useState(false);
  const active = useRef(true);
  const sending = useRef(false);
  useEffect(() => {
    active.current = true;
    return () => {
      active.current = false;
    };
  }, []);
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (sending.current) return;
    if (!valid) return;
    const draft = { name, description, plan };
    sending.current = true;
    lock(true);
    fail("");
    try {
      // Keep the attempt even if the identity check loses its connection.
      const allocation = Object.fromEntries(fields.map(([field], i) => [field, String(amounts[i])]));
      const payload = { name, description, chainId: 44005, allocation };
      const request = JSON.stringify(payload);
      const last = JSON.parse(sessionStorage.getItem(storageKey) ?? "null");
      const key = last?.request === request ? last.key : crypto.randomUUID();
      sessionStorage.setItem(storageKey, JSON.stringify({ draft, request, key }));
      const current = await api<Me>("/me");
      if (!active.current) return;
      if (
        current.user.userId !== user.userId ||
        current.user.giteaLogin !== user.giteaLogin ||
        current.walletBinding?.walletAddress !== owner
      ) {
        location.reload();
        return;
      }
      const { asset, deployer } = await api<{ asset: Address; deployer: Address }>("/project-deployment");
      const client = await wallet(owner);
      if (!active.current) return;
      const signature = await client.signTypedData({
        domain: { name: "ContribFund", version: "1", chainId: 44005, verifyingContract: deployer },
        primaryType: "Plan",
        types: { Plan: [
          { name: "name", type: "string" }, { name: "symbol", type: "string" },
          { name: "asset", type: "address" }, { name: "founder", type: "address" },
          { name: "cap", type: "uint256" }, { name: "initial", type: "uint256" },
          { name: "incentive", type: "uint256" }, { name: "funding", type: "uint256" },
          { name: "unallocated", type: "uint256" },
        ] },
        message: {
          name: user.giteaLogin + "/" + name, symbol: name + "@" + user.giteaLogin,
          asset, founder: owner, cap, initial, incentive, funding, unallocated,
        },
      });
      if (!active.current) return;
      const { projectId } = await api<{ projectId: string }>("/projects", { ...payload, signature }, {
        "Idempotency-Key": key,
      });
      sessionStorage.removeItem(storageKey);
      if (active.current) router.push("/projects/" + projectId);
    } catch (err) {
      if (!active.current) return;
      fail(err instanceof TypeError
        ? "连接中断，已保留输入。请保持内容不变重试，以核对登记结果。"
        : message(err));
      lock(false);
    } finally {
      sending.current = false;
    }
  }
  return (
    <form onSubmit={submit} onChange={() => fail("")}>
      <fieldset disabled={busy} className="grid min-w-0 gap-6">
        <label className="grid gap-2 font-medium">
          项目名称
          <Input
            required
            name="name"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="CF-Lab"
            maxLength={64}
            pattern="[A-Za-z0-9]+(-[A-Za-z0-9]+)*"
          />
          <span className="break-words text-sm font-normal text-muted-foreground">
            字母或数字之间可用单个连字符，最多 64 个字符。
          </span>
        </label>
        <label className="grid gap-2 font-medium">
          项目简介（可选）
          <textarea
            name="description"
            value={description}
            onChange={(e) => setDescription(e.target.value)}
            rows={3}
            maxLength={2000}
            className="w-full rounded-xl border border-input bg-transparent p-3 font-normal"
          />
        </label>
        <div className="rounded-2xl bg-muted p-4 text-sm sm:p-5">
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-3">
            <dt className="text-muted-foreground">合约名称</dt>
            <dd className="break-all text-right font-medium">{user.giteaLogin}/{name || "仓库名"}</dd>
            <dt className="text-muted-foreground">资产符号</dt>
            <dd className="break-all text-right font-medium">{name || "仓库名"}@{user.giteaLogin}</dd>
            <dt className="text-muted-foreground">初始管理员</dt>
            <dd className="col-span-2 -mt-2 break-all font-mono text-xs sm:col-span-1 sm:mt-0 sm:text-right sm:text-sm">{owner}</dd>
          </dl>
          <p className="mt-4 border-t pt-3 text-muted-foreground">合约名称和资产符号在部署后公开且固定。</p>
        </div>
        <section aria-labelledby="allocation">
          <div className="mb-4 flex items-center justify-between">
            <h2 id="allocation" className="text-xl font-semibold">初始分配</h2>
            <Button type="button" variant="ghost" onClick={() => { setPlan(defaults); fail(""); }}>恢复默认</Button>
          </div>
          {fields.map(([field, label], i) => (
            <label key={field} className="mb-3 grid grid-cols-[6rem_minmax(0,1fr)_4rem] items-center gap-2 text-sm">
              {label}
              <Input required name={field} inputMode="decimal" maxLength={64}
                value={plan[field]} className="text-right tabular-nums"
                onChange={e => setPlan({ ...plan, [field]: e.target.value })} />
              <span className="text-right tabular-nums text-muted-foreground">
                {i === 0 ? "枚" : cap > 0n && amounts[i] >= 0n && amounts[i] <= cap
                  ? Number(amounts[i] * 10000n / cap) / 100 + "%" : "—"}
              </span>
            </label>
          ))}
          {!valid && <p role="alert" className="mb-2 text-sm text-destructive">
            请填写非负数量，最多六位小数。创始和激励须大于零，四项合计须等于有效上限。
          </p>}
          <p className="text-sm leading-6 text-muted-foreground">
            仅创始份额立即发行。钱包签名使用最小单位（1 枚 = 1,000,000）。上限固定，后续调整剩余额度需至少三分之二在外份额赞成。
          </p>
        </section>
        {restored && !error && (
          <p role="status">已恢复上次输入。保持内容不变重试，可找回已登记的项目。</p>
        )}
        {error && (
          <p role="alert" className="text-destructive">
            {error}
          </p>
        )}
        <Button disabled={!valid}>
          {busy ? "等待钱包签名与登记…" : "签名并创建项目"}
          <ArrowRight size={18} />
        </Button>
      </fieldset>
    </form>
  );
}
