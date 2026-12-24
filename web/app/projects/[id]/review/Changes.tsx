import { parsePatchFiles, type FileDiffMetadata } from "@pierre/diffs";
import { FileDiff } from "@pierre/diffs/react";
import { useTheme } from "next-themes";
import { useEffect, useState } from "react";
import { api, message } from "@/app/lib/client";
import { Button } from "@/components/ui/button";
import type { Pull } from "./page";

export function Changes({ base, pr }: { base: string; pr: Pull }) {
  const { resolvedTheme } = useTheme();
  const [files, setFiles] = useState<FileDiffMetadata[]>();
  const [index, select] = useState(0);
  const [error, fail] = useState("");

  useEffect(() => {
    let live = true;
    async function load() {
      const { diff } = await api<{ diff: string }>(base + "/repository?view=diff&pr=" + pr.number);
      if (!live) return;
      const latest = await api<{ pulls: Pull[] | null }>(base + "/repository?view=pulls");
      if (!live) return;
      const current = latest.pulls?.find((pull) => pull.number === pr.number);
      if (
        !current || !pr.head.sha || current.head.sha !== pr.head.sha ||
        current.user.id !== pr.user.id || current.base.repo.id !== pr.base.repo.id ||
        current.base.ref !== pr.base.ref || current.state !== pr.state || current.merged !== pr.merged
      ) {
        throw new Error("版本已变，请重新载入");
      }

      const parsed = parsePatchFiles(diff, { throwOnError: true }).flatMap((patch) => patch.files);
      if (diff.trim() && !parsed.length) throw new Error("无法解析代码差异，请到 Gitea 核对");
      setFiles(parsed);
    }
    void load().catch((err) => {
      if (live) fail(message(err));
    });
    return () => { live = false; };
  }, [base, pr]);

  if (error) {
    return (
      <div className="grid justify-items-start gap-3">
        <p role="alert" className="break-words text-destructive">{error}</p>
        <Button type="button" onClick={() => location.reload()}>重新载入</Button>
      </div>
    );
  }
  if (!files) return <p role="status">正在核对差异…</p>;
  if (!files.length) return <p role="status">没有可显示的文件变更</p>;

  const file = files[index];
  return (
    <>
      <h3 className="pt-3 text-lg font-semibold">文件变更 · {files.length}</h3>
      <div className="grid min-w-0 grid-cols-1 items-start gap-4 lg:grid-cols-[16rem_minmax(0,1fr)]">
        <nav aria-label="变更文件" className="max-h-64 space-y-1 overflow-y-auto rounded-2xl border p-2 lg:max-h-[65vh]">
          {files.map((item, i) => (
            <Button
              key={i}
              type="button"
              variant="ghost"
              aria-pressed={index === i}
              onClick={() => select(i)}
              className="h-auto min-h-12 w-full justify-start rounded-xl px-3 py-3 text-left text-sm aria-pressed:bg-muted"
            >
              <span className="min-w-0 flex-1 break-all font-mono">
                {item.prevName && item.prevName + " → "}{item.name}
              </span>
              {item.hunks.length > 0 && (
                <>
                  <span className="tabular-nums text-green-700 dark:text-green-300">
                    +{item.hunks.reduce((sum, hunk) => sum + hunk.additionLines, 0)}
                  </span>
                  <span className="tabular-nums text-red-700 dark:text-red-300">
                    −{item.hunks.reduce((sum, hunk) => sum + hunk.deletionLines, 0)}
                  </span>
                </>
              )}
            </Button>
          ))}
        </nav>
        <div className="min-w-0 rounded-2xl border">
          {file.hunks.length ? (
            <div role="region" aria-label="代码差异" className="min-w-0 overflow-x-auto">
              <FileDiff
                fileDiff={file}
                options={{
                  disableFileHeader: true,
                  diffStyle: "unified",
                  disableLineNumbers: true,
                  diffIndicators: "classic",
                  overflow: "scroll",
                  theme: { light: "github-light-high-contrast", dark: "github-dark-high-contrast" },
                  themeType: resolvedTheme === "dark" ? "dark" : "light",
                  onPostRender: (node) => {
                    node.shadowRoot?.querySelectorAll<HTMLElement>("code[data-code]").forEach((column) => {
                      column.tabIndex = 0;
                    });
                  },
                  unsafeCSS: `
                    code[data-code]:focus-visible { outline: 2px solid var(--ring); outline-offset: -2px; }
                    [data-diff-span], [data-diff-span] span { color: var(--foreground) !important; }
                  `,
                }}
              />
            </div>
          ) : (
            <p className="break-all p-5 text-sm">{file.name} · 无可定位的文本行，请到 Gitea 核对文件</p>
          )}
        </div>
      </div>
    </>
  );
}
