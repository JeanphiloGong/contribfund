"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { api, message, wallet, type Me } from "../../lib/client";

export default function WalletPage() {
  const [me,setMe] = useState<Me>();
  const [status,setStatus] = useState("正在读取账户…");
  const [busy,setBusy] = useState(false);
  useEffect(() => {
    void api<Me>("/me").then(user => { setMe(user); setStatus(""); }).catch(e => setStatus(message(e)));
  }, []);
  async function bind() {
    setBusy(true);
    try {
      const client = await wallet();
      const input = { chainId:44005, walletAddress:client.account.address };
      const challenge = await api<{ nonce:string; message:string }>("/wallet-bindings/nonce",input);
      const signature = await client.signMessage({ message:challenge.message });
      const result = await api<Pick<Me,"walletBinding">>("/wallet-bindings/verify",{...input,nonce:challenge.nonce,signature});
      setMe(current => current && {...current,walletBinding:result.walletBinding});
      setStatus("钱包已绑定");
    } catch (error) { setStatus(message(error)); }
    finally { setBusy(false); }
  }
  return <><h1>绑定钱包</h1><section>
    {me ? (me.walletBinding ? <code>{me.walletBinding.walletAddress}</code> :
      <button disabled={busy} onClick={bind}>连接钱包并签名</button>) :
      <a href="/api/v1/auth/gitea/start?returnTo=%2Fsettings%2Fwallet">登录</a>}
    <p role="status">{status}</p><Link href="/projects/new">创建仓库</Link>
  </section></>;
}
