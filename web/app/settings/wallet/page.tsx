"use client";

import Image from "next/image";
import { ArrowRight, CircleHelp, LockKeyhole, Wallet } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Dialog, DialogContent, DialogTitle, DialogDescription, DialogTrigger } from "@/components/ui/dialog";
import { useEffect, useState } from "react";
import { api, message, wallet, type Me } from "../../lib/client";

export default function WalletPage() {
  const [me, setMe] = useState<Me | null>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState("");

  function failed(err: unknown) {
    if (err instanceof Error && err.message === "AUTHENTICATION_REQUIRED") {
      setMe(null);
    } else {
      setError(message(err));
    }
  }

  useEffect(() => {
    let active = true;
    api<Me>("/me").then(
      user => { if (active) setMe(user); },
      err => { if (active) failed(err); },
    );
    return () => { active = false; };
  }, []);

  async function bind() {
    setError("");
    setBusy("等待钱包连接…");
    try {
      const client = await wallet();
      const input = { chainId: client.chain.id, walletAddress: client.account.address };
      const challenge = await api<{ nonce: string; message: string }>("/wallet-bindings/nonce", input);
      setBusy("请在钱包中确认签名…");
      const signature = await client.signMessage({ message: challenge.message });
      setBusy("正在核对绑定…");
      await api("/wallet-bindings/verify", { ...input, nonce: challenge.nonce, signature });
      setMe(undefined);
      setMe(await api<Me>("/me"));
    } catch (err) {
      failed(err);
    } finally {
      setBusy("");
    }
  }

  const binding = me?.walletBinding;
  return (
    <section aria-labelledby="title" className="mx-auto grid min-h-[calc(100svh-4.5rem)] max-w-6xl content-center items-center gap-7 px-6 py-10 md:grid-cols-2 md:gap-12 md:px-10 md:pb-24">
      <Image src="/wallet.svg" width={480} height={420} alt="" priority
        className="mx-auto w-48 sm:w-60 md:w-full md:max-w-lg" />
      <div className="mx-auto w-full min-w-0 max-w-[26rem]">
        <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
          <span className="size-2.5 rounded-full bg-brand ring-1 ring-black/10" />
          Aevum 测试网 <span className="text-border">/</span> 44005
        </div>
        <h1 id="title" className="mt-4 mb-5 text-4xl font-bold tracking-tight lg:text-5xl">
          {binding ? "钱包已绑定" : "绑定钱包"}
        </h1>
        {me === null && <>
          <p className="leading-7 text-muted-foreground">登录 Gitea 并绑定钱包，用这个地址接收贡献奖励、管理新建项目的合约。</p>
          <Button asChild className="mt-8 h-13 w-full">
            <a href="/api/v1/auth/gitea/start?returnTo=%2Fsettings%2Fwallet">
              使用 Gitea 登录 <ArrowRight size={20} />
            </a>
          </Button>
        </>}
        {me && <>
          <p className="mb-5 break-all text-muted-foreground">
            Gitea 账户 <strong className="text-foreground">@{me.user.giteaLogin}</strong>
          </p>
          {binding ? <>
            <label className="text-sm font-medium" htmlFor="address">已绑定地址</label>
            <Input id="address" readOnly value={binding.walletAddress} onFocus={e => e.target.select()}
              className="mt-2 bg-muted font-mono text-sm" />
            <p className="mt-4 leading-7 text-muted-foreground">此地址用于接收贡献奖励，也是新建项目的初始合约管理员。</p>
          </> : <>
            <p className="leading-7 text-muted-foreground">请确认钱包地址。绑定后，该地址将用于接收奖励和管理新建项目的合约。</p>
            <Button className="mt-8 h-13 w-full" disabled={!!busy} onClick={bind}>
              <Wallet size={19} /> <span aria-live="polite">{busy || "连接钱包并签名"}</span>
            </Button>
          </>}
        </>}
        {me === undefined && !error && <p role="status">{busy || "正在读取账户…"}</p>}
        {error && <p role="alert" className="mt-4 text-sm break-words text-destructive">{error}</p>}
        {me === undefined && error && <Button className="mt-6 w-full" onClick={() => location.reload()}>重新加载</Button>}
        {!binding && <div className="mt-5 flex flex-wrap items-center justify-center gap-x-2 text-sm text-muted-foreground">
          <LockKeyhole size={15} />
          签名验证无需支付 Gas 费
          <Dialog>
            <DialogTrigger className="grid size-8 place-items-center rounded-full hover:bg-muted" aria-label="了解钱包签名">
              <CircleHelp size={17} />
            </DialogTrigger>
            <DialogContent>
              <DialogTitle className="mb-3 pr-8 text-xl font-semibold">为什么需要签名？</DialogTitle>
              <DialogDescription className="leading-7 text-muted-foreground">
                签名用来证明你控制这个地址。请核对站点、钱包地址和链 ID 44005。绑定只需签署一次性消息，如果钱包要求转账或授权代币，请取消。
              </DialogDescription>
            </DialogContent>
          </Dialog>
        </div>}
      </div>
    </section>
  );
}
