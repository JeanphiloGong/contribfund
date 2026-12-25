"use client";

import { useInbox } from "@/app/notifications/inbox";
import { Bell, Moon, Plus, Sun, Wallet } from "lucide-react";
import Link from "next/link";
import { useTheme } from "next-themes";
import { Button } from "@/components/ui/button";

export function Header() {
  const { page, error } = useInbox();
  const { resolvedTheme, setTheme } = useTheme();
  return (
    <header className="flex h-18 items-center justify-between border-b px-4 sm:px-8 lg:px-14">
      <Link className="flex items-center gap-2 text-xl font-extrabold tracking-tight" href="/">
        <svg aria-hidden="true" className="size-8" viewBox="0 0 32 32" fill="currentColor">
          <path d="M0 9 9 0h20v8H10v16h19v8H9l-9-9z" />
          <path d="M14 12h8v8h-8z" />
          <path fill="#a9df22" d="M24 12h8v8h-8z" />
        </svg>
        ContribFund
      </Link>
      <nav className="flex items-center gap-2 sm:gap-5" aria-label="主导航">
        <Link
          href="/projects/new"
          aria-label="创建项目"
          className="flex min-h-11 items-center gap-1 text-sm font-medium"
        >
          <Plus size={18} />
          <span className="hidden sm:inline">创建项目</span>
        </Link>
        <Link
          href="/settings/wallet"
          className="flex items-center gap-2 text-sm font-medium"
          aria-label="钱包设置"
        >
          <Wallet size={19} />
          <span className="hidden sm:inline">钱包设置</span>
        </Link>
        <Link href="/notifications" className="relative grid size-9 place-items-center"
          aria-label={page ? "通知中心，未读 " + page.unread : error && error !== "login" ? "通知读取失败" : "通知中心"}>
          <Bell size={19} />
          {page && page.unread > 0 && (
            <span className="absolute -right-1 top-0 rounded-full bg-foreground px-1 text-xs text-background">
              {page.unread > 99 ? "99+" : page.unread}
            </span>
          )}
          {error && error !== "login" && <span className="absolute right-0 top-0 text-xs">!</span>}
        </Link>
        <Button
          variant="ghost"
          size="icon"
          aria-label="切换明暗主题"
          onClick={() => setTheme(resolvedTheme === "dark" ? "light" : "dark")}
        >
          <Moon size={20} className="dark:hidden" />
          <Sun size={20} className="hidden dark:block" />
        </Button>
      </nav>
    </header>
  );
}
