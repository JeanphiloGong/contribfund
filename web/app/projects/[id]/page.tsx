"use client";
import Link from "next/link";
import { useParams } from "next/navigation";
import { useEffect, useState } from "react";
import type { Address } from "viem";
import { Button } from "@/components/ui/button";
import { api, message } from "@/app/lib/client";
import Portfolio from "./portfolio";

const states = { pending: "等待部署", deploying: "部署中", deployed: "部署与创始发行已确认", failed: "创建失败" };
type Project = {
  path: string;
  description: string;
  gitea: { repositoryId: string } | null;
  contract: {
    status: keyof typeof states;
    name: string;
    symbol: string;
    deploymentTxHash: string | null;
    contractAddress: Address | null;
  };
};
export default function Page() {
  const { id } = useParams<{ id: string }>();
  return <Detail key={id} id={id} />;
}

function Detail({ id }: { id: string }) {
  const [project, set] = useState<Project>();
  const [error, fail] = useState("");
  useEffect(() => {
    let seq = 0,
      timer: ReturnType<typeof setTimeout>;
    async function load() {
      clearTimeout(timer);
      const current = ++seq;
      try {
        const p = await api<Project>("/projects/" + encodeURIComponent(id));
        if (current !== seq) return;
        fail("");
        set(p);
        if (p.contract.status === "pending" || p.contract.status === "deploying")
          timer = setTimeout(load, 4000);
      } catch (err) {
        if (current === seq) {
          set(undefined);
          fail(message(err));
        }
      }
    }
    function visibility() {
      clearTimeout(timer);
      seq++;
      set(undefined);
      if (!document.hidden) void load();
    }
    void load();
    window.addEventListener("focus", load);
    document.addEventListener("visibilitychange", visibility);
    return () => {
      seq++;
      clearTimeout(timer);
      window.removeEventListener("focus", load);
      document.removeEventListener("visibilitychange", visibility);
    };
  }, [id]);
  const contract = project?.contract;
  return (
    <section className="mx-auto max-w-3xl px-5 py-12">
      <p className="text-sm text-muted-foreground">项目详情 · Aevum 测试网</p>
      <h1 className="my-3 break-all text-3xl font-bold">{project?.path ?? "项目详情"}</h1>
      <p className="break-all text-sm text-muted-foreground">项目 ID {id}</p>
      {error && (
        <div role="alert" className="mt-5 grid justify-items-start gap-3">
          {error}
          <Button onClick={() => location.reload()}>重新读取</Button>
        </div>
      )}
      {!error && !project && <p role="status">正在读取项目…</p>}
      {project && contract && (
        <>
          {project.description && (
            <p className="mt-5 whitespace-pre-wrap break-words">{project.description}</p>
          )}
          <dl className="my-7 grid grid-cols-[auto_minmax(0,1fr)] gap-4 rounded-2xl border p-5 text-sm">
            <dt>仓库 ID</dt>
            <dd>{project.gitea?.repositoryId ?? (contract.status === "failed" ? "建仓失败" : "等待建仓")}</dd>
            <dt>合约名称</dt>
            <dd className="break-all">{contract.name}</dd>
            <dt>资产符号</dt>
            <dd className="break-all">{contract.symbol}</dd>
            <dt>合约状态</dt>
            <dd role="status" className="font-semibold">
              {states[contract.status]}
              {contract.status === "deploying" && "，等待链上确认"}
            </dd>
            <dt>交易哈希</dt>
            <dd className="break-all font-mono">{contract.deploymentTxHash ?? "尚未签名"}</dd>
            <dt>份额合约</dt>
            <dd className="break-all font-mono">
              {contract.status === "deployed" ? contract.contractAddress : "尚未发布"}
            </dd>
          </dl>
          {contract.status === "failed" && (
            <p role="alert">自动处理已停止，请保留项目 ID 和交易哈希供核查。</p>
          )}
          {contract.status === "deployed" && contract.contractAddress && (
            <>
              <Button asChild>
                <Link href={"/projects/" + id + "/allocation"}>额度调整与投票</Link>
              </Button>
              <Button asChild variant="ghost" className="ml-2 border">
                <Link href={"/projects/" + id + "/funding"}>项目融资</Link>
              </Button>
              <Portfolio token={contract.contractAddress} id={id} />
            </>
          )}
        </>
      )}
    </section>
  );
}
