"use client";

import { CheckCheck, Inbox } from "lucide-react";
import { Button } from "@/components/ui/button";
import { categories } from "@/app/lib/client";
import { useInbox } from "./inbox";

const tabs = { "": "全部", ...categories };
const keys = Object.keys(tabs) as (keyof typeof tabs)[];

export default function Notifications() {
  const { page, error, busy, mark, refresh, older, filters, filterBy } = useInbox();
  const counts = page?.byCategory ?? {};
  const total = Object.values(counts).reduce((sum, value) => sum + value, 0);
  const selected = filters.category as keyof typeof categories | "";
  const unread = selected ? counts[selected] ?? 0 : total;
  const scoped = filters.category || filters.projectId;
  return (
    <section className="mx-auto max-w-5xl px-5 py-10 sm:px-8 sm:py-14">
      <h1 className="mb-8 text-3xl font-bold tracking-tight sm:text-4xl">通知中心</h1>
      {error === "login" ? (
        <Button asChild>
          <a href="/api/v1/auth/gitea/start?returnTo=%2Fnotifications">登录后查看通知</a>
        </Button>
      ) : error ? (
        <div role="alert">{error} <Button onClick={() => refresh()}>重新读取</Button></div>
      ) : !page ? (
        <p role="status">读取通知中…</p>
      ) : (
        <>
          <div role="group" aria-label="通知分类" className="mb-6 flex flex-wrap gap-1 sm:gap-2">
            {keys.map(key => (
              <Button key={key} disabled={busy} variant={key === selected ? "default" : "ghost"}
                aria-pressed={key === selected} className="h-10 gap-2 px-3 text-sm sm:px-4"
                onClick={() => filterBy({ category: key })}>
                {tabs[key]} <span className="text-xs tabular-nums opacity-80">{key ? counts[key] ?? 0 : total}</span>
              </Button>
            ))}
          </div>
          <div className="flex flex-wrap items-center gap-4 border-y py-4 text-sm">
            <select aria-label="按项目筛选" disabled={busy} value={filters.projectId}
              className="h-10 w-full max-w-full rounded-xl border bg-background px-3 sm:w-auto sm:max-w-72"
              onChange={e => filterBy({ projectId: e.target.value })}>
              <option value="">全部项目</option>
              {page.projects.map(p => <option key={p.id} value={p.id}>{p.label}</option>)}
            </select>
            <label className="flex items-center gap-2">
              <input className="size-4 accent-foreground" type="checkbox" checked={filters.unreadOnly} disabled={busy}
                onChange={e => filterBy({ unreadOnly: e.target.checked })} />
              仅看未读
            </label>
            <p role="status" className="text-muted-foreground sm:ml-auto">当前未读 {unread} 封</p>
            {!older && page.through && (
              <Button disabled={busy || !unread} variant="ghost" className="border text-sm"
                onClick={() => void mark({ through: page.through! })}>
                <CheckCheck aria-hidden="true" size={16} />
                {scoped ? "将筛选结果标为已读" : "全部已读"}
              </Button>
            )}
          </div>
          {!page.items.length && (
            <div className="grid justify-items-center gap-4 py-20 text-muted-foreground">
              <Inbox aria-hidden="true" size={36} strokeWidth={1.5} />
              <p>{older ? "没有更早的消息" : filters.unreadOnly ?
                "当前范围没有未读通知" : scoped ? "没有符合条件的通知" : "暂无通知"}</p>
            </div>
          )}
          <ul aria-busy={busy} className="mb-6 divide-y">
            {page.items.map(item => {
              const wallet = item.category === "system" && item.kind === "wallet_review" && item.resource === "settings";
              const project = page.projects.find(p => p.id === item.projectId);
              return (
                <li key={item.id} className="flex flex-wrap items-center justify-between gap-3 py-5">
                  <div className="min-w-0">
                    <p className="break-all text-sm text-muted-foreground">
                      {categories[item.category]}{project && " · " + project.label}
                    </p>
                    <p className={"my-1 break-all " + (item.readAt ? "text-muted-foreground" : "font-semibold")}>{item.summary}</p>
                    <p className="text-sm text-muted-foreground">
                      {!item.readAt && <span aria-hidden="true" className="mr-1.5 inline-block size-2 rounded-full bg-foreground" />}
                      {item.readAt ? "已读" : "未读"} · <time dateTime={item.createdAt}>{new Date(item.createdAt).toLocaleString()}</time>
                    </p>
                  </div>
                  {(wallet || !item.readAt) && (
                    <Button variant="ghost" className="border" disabled={busy}
                      aria-label={(wallet ? "查看钱包" : "标为已读") + " · " + item.summary}
                      onClick={() => void mark({ id: item.id }, wallet ? "/settings/wallet" : undefined)}>
                      {wallet ? "查看钱包" : "标为已读"}
                    </Button>
                  )}
                </li>
              );
            })}
          </ul>
          <div className="flex gap-4">
            {older && <Button disabled={busy} onClick={() => refresh()}>回到最新</Button>}
            {page.next && <Button variant="ghost" className="border" disabled={busy}
              onClick={() => refresh(page.next!)}>更早的消息</Button>}
          </div>
        </>
      )}
    </section>
  );
}
