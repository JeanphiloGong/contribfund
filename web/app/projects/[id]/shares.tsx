"use client";

import { useState } from "react";
import { erc20Abi, formatUnits, parseUnits, type Address, type Hash } from "viem";
import { explorer, message, reader, shareAbi, wallet } from "../../lib/client";

export type ProjectToken = { name:string; symbol:string; contractAddress:Address; deploymentTxHash:Hash };

export function Shares({token, bound, canMaintain}:{token:ProjectToken; bound?:Address; canMaintain:boolean}) {
  const address = token.contractAddress;
  const [amount,setAmount] = useState("");
  const [balances,setBalances] = useState<{ shares:bigint; stable:bigint; reserve:bigint; started:boolean }>();
  const [status,setStatus] = useState("");
  const [busy,setBusy] = useState(false);
  const [hash,setHash] = useState<Hash>();
  const [pending,setPending] = useState(false);
  async function read(account:Address) {
    const stable = await reader.readContract({address,abi:shareAbi,functionName:"settlementToken"});
    const [shares,balance,reserve,started] = await Promise.all([
      reader.readContract({address,abi:shareAbi,functionName:"balanceOf",args:[account]}),
      reader.readContract({address:stable,abi:erc20Abi,functionName:"balanceOf",args:[account]}),
      reader.readContract({address,abi:shareAbi,functionName:"reserve"}),
      reader.readContract({address,abi:shareAbi,functionName:"issuanceStarted"}),
    ]);
    setBalances({shares,stable:balance,reserve,started});
  }
  async function action(kind:"read"|"deposit"|"initialize"|"redeem"|"check") {
    setBusy(true);
    try {
      if (!bound) throw new Error("请先绑定钱包。");
      const client = await wallet(bound);
      if (kind === "read") { await read(bound); return; }
      async function confirm(tx:Hash) {
        setHash(tx);
        setPending(true);
        const receipt = await reader.waitForTransactionReceipt({hash:tx,timeout:30_000});
        setHash(receipt.transactionHash);
        setPending(false);
        if (receipt.status !== "success") throw new Error("交易已回滚。");
        return receipt;
      }
      if (kind === "check" && hash) {
        await confirm(hash); await read(bound); setStatus("已核对链上交易。"); return;
      }
      if (!/^\d+(\.\d{1,6})?$/.test(amount) || parseUnits(amount,6) <= 0n) throw new Error("请输入正数，最多 6 位小数。");
      const quantity = parseUnits(amount,6);
      if (kind === "deposit") {
        const stable = await reader.readContract({address,abi:shareAbi,functionName:"settlementToken"});
        const allowance = await reader.readContract({address:stable,abi:erc20Abi,functionName:"allowance",args:[bound,address]});
        if (allowance < quantity) {
          await confirm(await client.writeContract({address:stable,abi:erc20Abi,functionName:"approve",args:[address,quantity]}));
        }
        await confirm(await client.writeContract({address,abi:shareAbi,functionName:"deposit",args:[quantity]}));
      } else if (kind === "initialize") {
        await confirm(await client.writeContract({address,abi:shareAbi,functionName:"initializeShares",args:[bound,quantity]}));
      } else if (kind === "redeem") {
        await confirm(await client.writeContract({address,abi:shareAbi,functionName:"redeem",args:[quantity]}));
      }
      await read(bound);
      setStatus("已确认，余额已更新。");
    } catch (error) { setStatus(message(error)); }
    finally { setBusy(false); }
  }
  return <section><h2>仓库份额</h2>
    <p>{token.name} · {token.symbol}</p>
    <div className="row"><a href={explorer+"/address/"+address}>合约地址</a>
      <a href={explorer+"/tx/"+token.deploymentTxHash}>部署回执</a>
      <button disabled={busy || !bound} onClick={() => void action("read")}>读取钱包余额</button></div>
    {balances && <p>持有 {formatUnits(balances.shares,6)} 份 · 钱包 {formatUnits(balances.stable,6)} tUSD8 · 储备 {formatUnits(balances.reserve,6)} tUSD8</p>}
    <label>份额或 tUSD8 数量<input value={amount} onChange={e=>setAmount(e.target.value)} inputMode="decimal"/></label>
    <div className="row">
      {canMaintain && <button disabled={busy || pending || !bound} onClick={()=>void action("deposit")}>存入 tUSD8</button>}
      {canMaintain && balances && !balances.started && <button disabled={busy || pending} onClick={()=>void action("initialize")}>初始化首批份额</button>}
      <button disabled={busy || pending || !bound} onClick={()=>void action("redeem")}>兑换为 tUSD8</button>
      {pending && <button disabled={busy} onClick={()=>void action("check")}>查询原交易</button>}
      {hash && <a href={explorer+"/tx/"+hash}>交易回执</a>}
    </div><p role="status">{status}</p>
  </section>;
}
