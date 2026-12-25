"use client";

import { ArrowLeft, GitMerge, GitPullRequest, GitPullRequestClosed } from "lucide-react";
import Link from "next/link";
import { useParams } from "next/navigation";
import { useEffect, useState } from "react";
import { api, message } from "@/app/lib/client";
import { Button } from "@/components/ui/button";
import { Recovery } from "./Recovery";

type Project = { path: string; gitea: { repositoryId: string } | null };
export type Pull = {
  number: number;
  title: string;
  state: string;
  merged: boolean;
  user: { id: number; login: string };
  head: { sha: string };
  base: { ref: string; repo: { id: number; default_branch: string } };
};

export default function Page() {
  const { id } = useParams<{ id: string }>();
  return <Workspace key={id} base={"/projects/" + encodeURIComponent(id)} />;
}

function Workspace({ base }: { base: string }) {
  const [project, setProject] = useState<Project>();
  const [pulls, setPulls] = useState<Pull[]>();
  const [pr, select] = useState<Pull>();
  const [error, fail] = useState("");

  useEffect(() => {
    let live = true;
    async function load() {
      const current = await api<Project>(base);
      if (!live) return;
      setProject(current);
      if (!current.gitea) return;
      const result = await api<{ pulls: Pull[] | null }>(base + "/repository?view=pulls");
      if (!live) return;
      const selected = new URLSearchParams(location.search).get("pr");
      setPulls(result.pulls ?? []);
      select(result.pulls?.find((pull) => String(pull.number) === selected));
    }
    void load().catch((err) => {
      if (live) fail(message(err));
    });
    return () => { live = false; };
  }, [base]);

  return (
    <div className="mx-auto max-w-7xl space-y-6 px-5 py-8 sm:py-12">
      <div>
        <Link href={base} className="inline-flex max-w-full items-center gap-2 break-all text-sm text-muted-foreground hover:underline">
          <ArrowLeft size={16} aria-hidden="true" />
          {project?.path ?? "项目详情"}
        </Link>
        <h1 className="mt-3 text-3xl font-bold">合并请求</h1>
      </div>
      {error ? (
        <div className="grid justify-items-start gap-3">
          <p role="alert" className="break-words text-destructive">{error}</p>
          <Button type="button" onClick={() => location.reload()}>重新读取</Button>
        </div>
      ) : project && !project.gitea ? (
        <p role="status">仓库尚未就绪</p>
      ) : !pulls ? (
        <p role="status">正在读取合并请求…</p>
      ) : pulls.length === 0 ? (
        <p role="status">还没有合并请求</p>
      ) : (
        <ul aria-label="合并请求" className="max-h-72 space-y-1 overflow-y-auto rounded-2xl border p-2">
          {pulls.map((pull) => {
            const open = pull.state === "open";
            const Icon = pull.merged ? GitMerge : open ? GitPullRequest : GitPullRequestClosed;
            return (
              <li key={pull.number}>
                <Button
                  type="button"
                  variant="ghost"
                  aria-pressed={pull.number === pr?.number}
                  onClick={() => {
                    const url = new URL(location.href);
                    url.searchParams.set("pr", String(pull.number));
                    history.replaceState(null, "", url);
                    select(pull);
                  }}
                  className="h-auto min-h-12 w-full justify-start rounded-xl px-3 py-3 text-left text-sm aria-pressed:bg-muted"
                >
                  <span className="font-mono text-muted-foreground">#{pull.number}</span>
                  <span className="min-w-0 flex-1 break-words">{pull.title}</span>
                  <span className="flex shrink-0 items-center gap-1.5 text-xs">
                    <Icon size={15} aria-hidden="true" />
                    {pull.merged ? "已合并" : open ? "开放中" : "已关闭"}
                  </span>
                </Button>
              </li>
            );
          })}
        </ul>
      )}
      {pr && (
        <section className="min-w-0 space-y-3">
          <h2 className="break-words text-xl font-semibold">#{pr.number} {pr.title}</h2>
          <p className="break-all text-sm text-muted-foreground">{pr.user.login} → {pr.base.ref}</p>
          <code className="block break-all text-sm">HEAD {pr.head.sha}</code>
          <Recovery key={pr.number + ":" + pr.head.sha} base={base} pr={pr} />
        </section>
      )}
    </div>
  );
}
