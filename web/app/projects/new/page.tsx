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
      }
    }
    void refresh();
    window.addEventListener("focus", refresh);
    return () => {
      seq++;
      window.removeEventListener("focus", refresh);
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
      {!error && me === undefined && <p role="status">读取账户中…</p>}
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
        <Create
          key={me.user.userId + me.walletBinding.walletAddress}
          user={me.user}
          owner={me.walletBinding.walletAddress}
        />
      )}
    </section>
  );
}

function Create({ user, owner }: { user: Me["user"]; owner: string }) {
  const router = useRouter();
  const storageKey = "contribfund:create:" + user.userId + ":" + owner;
  const [saved] = useState(() => JSON.parse(sessionStorage.getItem(storageKey) ?? "null")?.draft);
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
    const form = new FormData(e.currentTarget);
    const draft = {
      name: String(form.get("name")),
      description: String(form.get("description")),
      tokenSymbol: String(form.get("tokenSymbol")).toUpperCase(),
    };
    sending.current = true;
    lock(true);
    fail("");
    try {
      const current = await api<Me>("/me");
      if (!active.current) return;
      if (current.user.userId !== user.userId || current.walletBinding?.walletAddress !== owner) {
        location.reload();
        return;
      }
      const payload = { ...draft, chainId: 44005 };
      const request = JSON.stringify(payload);
      const last = JSON.parse(sessionStorage.getItem(storageKey) ?? "null");
      const key = last?.request === request ? last.key : crypto.randomUUID();
      sessionStorage.setItem(storageKey, JSON.stringify({ draft, request, key }));
      const { projectId } = await api<{ projectId: string }>("/projects", payload, {
        "Idempotency-Key": key,
      });
      sessionStorage.removeItem(storageKey);
      if (active.current) router.push("/projects/" + projectId);
    } catch (err) {
      fail(message(err));
      lock(false);
    } finally {
      sending.current = false;
    }
  }
  return (
    <form onSubmit={submit}>
      <fieldset disabled={busy} className="grid min-w-0 gap-6">
        <label className="grid gap-2 font-medium">
          项目名称
          <Input
            required
            name="name"
            defaultValue={saved?.name}
            placeholder="CF-Lab"
            maxLength={64}
            pattern="[A-Za-z0-9]+(-[A-Za-z0-9]+)*"
          />
          <span className="break-words text-sm font-normal text-muted-foreground">
            仓库所有者 {user.giteaLogin} · 名称支持字母、数字和单个连接符
          </span>
        </label>
        <label className="grid gap-2 font-medium">
          项目简介（可选）
          <textarea
            name="description"
            defaultValue={saved?.description}
            rows={3}
            maxLength={2000}
            className="w-full rounded-xl border border-input p-3 font-normal"
          />
        </label>
        <label className="grid gap-2 font-medium">
          代币符号
          <Input
            required
            name="tokenSymbol"
            defaultValue={saved?.tokenSymbol}
            placeholder="CFLAB"
            maxLength={12}
            pattern="[a-zA-Z0-9]{2,12}"
          />
          <span className="text-sm font-normal text-muted-foreground">
            2–12 个字母或数字，自动转成大写
          </span>
        </label>
        <p className="rounded-xl bg-muted p-4 text-sm">
          初始合约管理员<code className="mt-1 block break-all">{owner}</code>
        </p>
        {saved && <p role="status">已恢复上次提交。保留原内容重试可找回同一项目。</p>}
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
