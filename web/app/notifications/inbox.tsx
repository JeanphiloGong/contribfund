"use client";

import { createContext, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { usePathname } from "next/navigation";
import { api, message, type InboxPage } from "@/app/lib/client";

const initial = { category: "", projectId: "", unreadOnly: false };

function query(filters: typeof initial, before = "") {
  const params = new URLSearchParams();
  if (filters.category) params.set("category", filters.category);
  if (filters.projectId) params.set("projectId", filters.projectId);
  if (filters.unreadOnly) params.set("unreadOnly", "true");
  if (before) params.set("before", before);
  return params.size ? "?" + params.toString() : "";
}

function useMessages() {
  const path = usePathname();
  const [page, setPage] = useState<InboxPage>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [view, setView] = useState({ filters: initial, before: "", path });
  const { filters, before } = view;
  const writing = useRef(false);
  const seq = useRef(0);
  const viewer = useRef("");

  function refresh(cursor = "", next = filters) {
    seq.current++;
    setView({ filters: next, before: cursor, path });
    setError("");
    setBusy(true);
  }

  function failed(e: unknown) {
    setPage(undefined);
    setError(e instanceof Error && e.message === "AUTHENTICATION_REQUIRED" ? "login" : message(e));
  }

  useEffect(() => {
    if (path !== view.path) {
      setPage(undefined);
      setView({ filters: initial, before: "", path });
      return;
    }
    async function load(clear: boolean) {
      const request = ++seq.current;
      if (clear) {
        setPage(undefined);
        setError("");
        writing.current = false;
      }
      if (document.hidden) return;
      try {
        const data = await api<InboxPage>("/me/notifications" + query(filters, before));
        if (request !== seq.current) return;
        const switched = viewer.current && viewer.current !== data.userId;
        viewer.current = data.userId;
        if (switched || (filters.projectId && !data.projects.some(p => p.id === filters.projectId))) {
          setPage(undefined);
          setView({ filters: initial, before: "", path });
          return;
        }
        setPage(data);
        setError("");
      } catch (e) {
        if (request === seq.current) failed(e);
      } finally {
        if (request === seq.current) {
          writing.current = false;
          setBusy(false);
        }
      }
    }
    const resume = () => void load(true);
    void load(false);
    const timer = window.setInterval(() => {
      if (!document.hidden && !writing.current) void load(false);
    }, 30000);
    window.addEventListener("focus", resume);
    document.addEventListener("visibilitychange", resume);
    return () => {
      seq.current++;
      clearInterval(timer);
      window.removeEventListener("focus", resume);
      document.removeEventListener("visibilitychange", resume);
    };
  }, [path, view]);

  async function mark(input: { id: string } | { through: string }, target?: string) {
    if (busy || writing.current || !page) return;
    const request = ++seq.current;
    writing.current = true;
    setBusy(true);
    try {
      await api("/me/notifications/read" + query(filters), input);
      if (request !== seq.current) return;
      if (target) window.location.assign(target);
      else refresh(before);
    } catch (e) {
      if (request === seq.current) {
        failed(e);
        writing.current = false;
        setBusy(false);
      }
    }
  }

  function filterBy(change: Partial<typeof initial>) {
    refresh("", { ...filters, ...change });
  }
  return { page, error, busy, refresh, mark, older: Boolean(before), filters, filterBy };
}

const Inbox = createContext<ReturnType<typeof useMessages> | null>(null);

export function InboxProvider({ children }: { children: ReactNode }) {
  const state = useMessages();
  return <Inbox.Provider value={state}>{children}</Inbox.Provider>;
}

export function useInbox() {
  return useContext(Inbox)!;
}
