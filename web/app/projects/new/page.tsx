"use client";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState, useRef, type FormEvent } from "react";
import { FolderGit2, ArrowRight } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { api, message, type Me } from "@/app/lib/client";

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
        提交后将自动创建 Gitea 仓库，部署份额合约和独立金库。发行额度稍后设置。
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

function Create({ user, owner }: { user: Me["user"]; owner: string }) {
  const router = useRouter();
  const storageKey = "contribfund:create:" + user.userId + ":" + owner;
  const [saved] = useState(() => JSON.parse(sessionStorage.getItem(storageKey) ?? "null")?.draft);
  const [name, setName] = useState<string>(saved?.name ?? "");
  const [description, setDescription] = useState<string>(saved?.description ?? "");
  const restored = saved && name === saved.name && description === saved.description;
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
    const draft = { name, description };
    sending.current = true;
    lock(true);
    fail("");
    try {
      // Keep the attempt even if the identity check loses its connection.
      const payload = { ...draft, chainId: 44005 };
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
      const { projectId } = await api<{ projectId: string }>("/projects", payload, {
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
        {restored && !error && (
          <p role="status">已恢复上次输入。保持内容不变重试，可找回已登记的项目。</p>
        )}
        {error && (
          <p role="alert" className="text-destructive">
            {error}
          </p>
        )}
        <Button>
          {busy ? "正在提交…" : "创建项目"}
          <ArrowRight size={18} />
        </Button>
      </fieldset>
    </form>
  );
}
