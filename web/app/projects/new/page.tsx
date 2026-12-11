"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState, type FormEvent } from "react";
import { api, message, type Me } from "../../lib/client";

export default function NewProject() {
  const router = useRouter();
  const [me,setMe] = useState<Me>();
  const [status,setStatus] = useState("正在读取账户…");
  const [busy,setBusy] = useState(false);
  useEffect(() => {
    void api<Me>("/me").then(user => { setMe(user); setStatus(""); }).catch(e => setStatus(message(e)));
  }, []);
  async function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const payload = {...Object.fromEntries(new FormData(event.currentTarget)),chainId:44005};
    const request = JSON.stringify(payload);
    const storageKey = "contribfund:create:" + me?.user.userId;
    setBusy(true);
    try {
      const previous = JSON.parse(sessionStorage.getItem(storageKey) ?? "null") as {request:string; key:string} | null;
      const key = previous?.request === request ? previous.key : crypto.randomUUID();
      sessionStorage.setItem(storageKey,JSON.stringify({request,key}));
      const {project} = await api<{ project:{projectId:string} }>("/projects",payload,{"Idempotency-Key":key});
      sessionStorage.removeItem(storageKey);
      router.push("/projects/" + project.projectId);
    } catch (error) { setStatus(message(error)); setBusy(false); }
  }
  return <><h1>创建仓库</h1><section>
    {me?.walletBinding ? <form onSubmit={create}>
      <label>仓库名称<input name="slug" required pattern="[a-z0-9]+(-[a-z0-9]+)*" maxLength={64}/></label>
      <label>显示名称<input name="displayName" required maxLength={120}/></label>
      <label>简介<textarea name="description" maxLength={2000}/></label>
      <label>代币符号<input name="tokenSymbol" required pattern="[a-zA-Z0-9]{2,12}"/></label>
      <button disabled={busy}>创建仓库</button>
    </form> : me ? <Link href="/settings/wallet">先绑定测试网钱包</Link> :
      <a href="/api/v1/auth/gitea/start?returnTo=%2Fprojects%2Fnew">登录</a>}
    <p role="status">{status}</p>
  </section></>;
}
