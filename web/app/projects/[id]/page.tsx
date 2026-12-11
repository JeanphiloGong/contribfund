"use client";

import Link from "next/link";
import { useParams } from "next/navigation";
import { useEffect, useState, type FormEvent } from "react";
import { formatUnits, parseUnits, type Address, type Hash } from "viem";
import { api, explorer, message, shareAbi, wallet, type Me } from "../../lib/client";
import { Shares, type ProjectToken } from "./shares";

type Project = {
  path:string; displayName:string; description:string; status:string; canMaintain:boolean;
  gitea:{ repositoryId:string } | null; token:ProjectToken | null;
};
type Pull = { number:number; title:string; merged:boolean; mergeable:boolean; state:string; user:{login:string} };
type File = { path:string; name:string; type:string; content?:string };
type Contribution = {
  contributionId:Hash; pullRequestNumber:number; mergeCommitSha:string; baseBranch:string;
  ruleVersion:number; ruleHash:string; minShares:string; maxShares:string; approvedShares:string|null;
  reason:string|null; transactionHash:Hash|null; issued:boolean;
};

export default function ProjectPage() {
  const {id} = useParams<{id:string}>();
  return <RepositoryPage key={id} id={id}/>;
}

function RepositoryPage({id}:{id:string}) {
  const path = "/projects/"+id;
  const [project,setProject] = useState<Project>();
  const [me,setMe] = useState<Me>();
  const [pulls,setPulls] = useState<Pull[]>([]);
  const [contributions,setContributions] = useState<Contribution[]>([]);
  const [files,setFiles] = useState<File[]>([]);
  const [display,setDisplay] = useState("");
  const [status,setStatus] = useState("正在读取仓库…");
  const [busy,setBusy] = useState(false);

  useEffect(() => {
    let cancelled = false;
    async function refresh() {
      try {
        const next = await api<Project>(path);
        if (cancelled) return;
        setProject(next);
        setStatus(s => s === "正在读取仓库…" ? "" : s);
        if (next.gitea) {
          const [{pulls}, review] = await Promise.all([
            api<{pulls:Pull[]|null}>(path+"/repository?view=pulls"),
            next.canMaintain ? api<{data:Contribution[]}>(path+"/contributions") : Promise.resolve({data:[]}),
          ]);
          if (!cancelled) { setPulls(pulls ?? []); setContributions(review.data); }
        }
      } catch (error) { if (!cancelled) setStatus(message(error)); }
    }
    void refresh();
    void api<Me>("/me").then(user=>{ if (!cancelled) setMe(user); }).catch(()=>{});
    const timer = window.setInterval(()=>void refresh(),2500);
    return ()=>{ cancelled=true; window.clearInterval(timer); };
  },[path]);

  async function run(action:()=>Promise<void>) {
    setBusy(true);
    try { setStatus(""); await action(); }
    catch (error) { setStatus(message(error)); }
    finally { setBusy(false); }
  }
  async function contents(filePath:string) {
    const result = await api<File[]|File>(path+"/repository?path="+encodeURIComponent(filePath));
    if (Array.isArray(result)) { setFiles(result); setDisplay(""); return; }
    if (!result.content) { setDisplay("此文件没有可显示的文本。"); return; }
    const raw = Uint8Array.from(atob(result.content),c=>c.charCodeAt(0));
    setDisplay(new TextDecoder().decode(raw));
  }
  function open(event:FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const body = Object.fromEntries(new FormData(event.currentTarget));
    void run(async()=>{ await api(path+"/pulls",body); setStatus("PR 已创建"); });
  }
  async function record(c:Contribution, hash?:Hash) {
    const result = await api<{status:string;transactionHash?:Hash}>(
      path+"/contributions/"+c.contributionId+"/issuance",hash ? {transactionHash:hash} : {},
    );
    if (result.status === "issued" || result.status === "reverted") {
      localStorage.removeItem("contribfund:issuance:"+c.contributionId);
    }
    setStatus(({issued:"份额已发行。",reverted:"交易已回滚，可重新签名。",
      submitted:"交易已提交，等待回执。",unknown:"等待节点找到原交易。",
      not_observed:"链上暂未看到发行事件。" } as Record<string,string>)[result.status] ?? result.status);
  }
  async function approve(c:Contribution,amount:string,reason:string) {
    if (!project?.token || !me?.walletBinding) throw new Error("请绑定管理员钱包并等待部署确认。");
    if (!/^\d+(\.\d{1,6})?$/.test(amount)) throw new Error("份额最多 6 位小数。");
    const key = "contribfund:issuance:"+c.contributionId;
    const previous = c.transactionHash ?? localStorage.getItem(key) as Hash|null;
    if (previous) { await record(c,previous); return; }
    const result = await api<{recipient:Address; shares:string}>(path+"/contributions/"+c.contributionId+"/approval",
      {shares:parseUnits(amount,6).toString(),reason});
    const client = await wallet(me.walletBinding.walletAddress);
    const hash = await client.writeContract({address:project.token.contractAddress,abi:shareAbi,functionName:"issueForContribution",
      args:[c.contributionId,result.recipient,BigInt(result.shares)]});
    localStorage.setItem(key,hash);
    await record(c,hash);
  }
  return <>
    <h1>{project?.path ?? "仓库"}</h1>
    {project?.description && <p>{project.description}</p>}
    {!me && <a href={"/api/v1/auth/gitea/start?returnTo="+encodeURIComponent("/projects/"+id)}>登录</a>}
    {me && !me.walletBinding && <Link href="/settings/wallet">绑定钱包</Link>}
    <p role="status">{status}</p>
    {project && !project.token && <p>{project.status === "failed" ? "建仓或部署失败" :
      project.gitea ? "仓库已可用。代币部署中。" : "正在创建仓库…"}</p>}
    {project?.gitea && <section><h2>代码与 PR</h2>
      <button disabled={busy} onClick={()=>void run(()=>contents(""))}>查看仓库文件</button>
      <ul>{files.map(file=><li key={file.path}><button disabled={busy} onClick={()=>void run(()=>contents(file.path))}>{file.path}</button></li>)}</ul>
      {display && <pre>{display}</pre>}
      {me && <form onSubmit={open}>
        <label>本仓库中的来源分支<input name="head" required/></label>
        <label>PR 标题<input name="title" required/></label>
        <button disabled={busy}>提交 PR</button>
      </form>}
      <ul>{pulls.map(pr=><li key={pr.number} className="row">
        <span>#{pr.number} {pr.title} · {pr.user.login} {pr.merged ? "已合并" : ""}</span>
        <button disabled={busy} onClick={()=>void run(async()=>{
          const result = await api<{diff:string}>(path+"/repository?view=diff&pr="+pr.number);
          setDisplay(result.diff);
        })}>查看 diff</button>
        {project.canMaintain && pr.state === "open" && !pr.merged && <button disabled={busy || !pr.mergeable} onClick={()=>void run(async()=>{
          await api(path+"/pulls/"+pr.number+"/merge",{}); setStatus("PR 已合并");
        })}>合并</button>}
      </li>)}</ul>
    </section>}
    {project?.canMaintain && project.gitea && <section><h2>贡献审核</h2>
      {contributions.length === 0 && <p>暂无待评估的合并 PR。</p>}
      {contributions.map(c=><section key={c.contributionId}>
        <h3>PR #{c.pullRequestNumber} · {c.baseBranch}</h3>
        <p>合并提交 <code>{c.mergeCommitSha}</code></p>
        <p>规则 v{c.ruleVersion} · {formatUnits(BigInt(c.minShares),6)}–{formatUnits(BigInt(c.maxShares),6)} 份 <code>{c.ruleHash}</code></p>
        {c.issued ? <p>已发放 {formatUnits(BigInt(c.approvedShares ?? "0"),6)} 份</p> : <form onSubmit={e=>{
          e.preventDefault();
          const form = new FormData(e.currentTarget);
          void run(()=>approve(c,String(form.get("amount")),String(form.get("reason"))));
        }}>
          <label>评估份额<input name="amount" inputMode="decimal" required
            defaultValue={c.approvedShares ? formatUnits(BigInt(c.approvedShares),6) : ""}/></label>
          <label>评估说明<textarea name="reason" required defaultValue={c.reason ?? ""}/></label>
          <button disabled={busy || !project.token}>批准并签名发行</button>
          {c.approvedShares && <button type="button" disabled={busy || !project.token} onClick={()=>void run(()=>{
            const saved = localStorage.getItem("contribfund:issuance:"+c.contributionId) as Hash|null;
            return record(c,saved ?? c.transactionHash ?? undefined);
          })}>核对发行回执</button>}
        </form>}
        {c.transactionHash && <a href={explorer+"/tx/"+c.transactionHash}>发行回执</a>}
      </section>)}
    </section>}
    {project?.token && <Shares key={project.token.contractAddress} token={project.token} bound={me?.walletBinding?.walletAddress} canMaintain={project.canMaintain}/>}
  </>;
}
