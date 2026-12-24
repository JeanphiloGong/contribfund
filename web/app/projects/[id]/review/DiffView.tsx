import type { FileDiffMetadata } from "@pierre/diffs";
import { FileDiff } from "@pierre/diffs/react";
import { useTheme } from "next-themes";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { ReviewForm, type Anchor } from "./ReviewForm";

export function DiffView({ file, endpoint, sha }: { file: FileDiffMetadata; endpoint?: string; sha: string }) {
  const [style, setStyle] = useState<"unified" | "split">("unified");
  const [anchor, setAnchor] = useState<Anchor>();
  const [busy, setBusy] = useState(false);
  const { resolvedTheme } = useTheme();

  function choose(side: Anchor["side"], line: number) {
    const path = side === "old" ? file.prevName ?? file.name : file.name;
    setAnchor({ path, side, line });
  }

  return (
    <>
      <div role="group" aria-label="差异布局" className="flex flex-wrap gap-2 border-b p-2">
        {(["unified", "split"] as const).map((mode) => (
          <Button
            key={mode}
            type="button"
            aria-pressed={style === mode}
            variant={style === mode ? "default" : "ghost"}
            className="h-11 px-4 text-sm"
            onClick={() => setStyle(mode)}
          >
            {mode === "split" ? "左右分栏" : "统一视图"}
          </Button>
        ))}
      </div>
      <div role="region" aria-label="代码差异" className="min-w-0 overflow-x-auto">
        <FileDiff
          fileDiff={file}
          options={{
            disableFileHeader: true,
            diffStyle: style,
            disableLineNumbers: false,
            diffIndicators: "classic",
            overflow: "scroll",
            theme: { light: "github-light-high-contrast", dark: "github-dark-high-contrast" },
            themeType: resolvedTheme === "dark" ? "dark" : "light",
            onLineClick: endpoint && !busy
              ? ({ annotationSide, lineNumber }) => choose(annotationSide === "deletions" ? "old" : "new", lineNumber)
              : undefined,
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
      {endpoint && (
        <>
          <label className="grid gap-2 p-4 text-sm font-medium sm:p-5">
            定位变更行
            <span className="font-normal text-muted-foreground">点击代码行或用键盘选择行号。未选行时评审整条 PR。</span>
            <select
              disabled={busy}
              className="h-12 w-full min-w-0 rounded-xl border border-input bg-background px-3 font-normal"
              value={anchor ? anchor.side + ":" + anchor.line : ""}
              onChange={(e) => {
                if (!e.target.value) return setAnchor(undefined);
                const [side, line] = e.target.value.split(":");
                choose(side === "old" ? "old" : "new", Number(line));
              }}
            >
              <option value="">选择行号</option>
              {file.hunks.flatMap((hunk) => [
                ...Array.from({ length: hunk.deletionCount }, (_, i) => {
                  const n = hunk.deletionStart + i;
                  return <option key={"old:" + n} value={"old:" + n}>旧 {n}</option>;
                }),
                ...Array.from({ length: hunk.additionCount }, (_, i) => {
                  const n = hunk.additionStart + i;
                  return <option key={"new:" + n} value={"new:" + n}>新 {n}</option>;
                }),
              ])}
            </select>
          </label>
          <ReviewForm
            endpoint={endpoint}
            sha={sha}
            anchor={anchor}
            clear={() => setAnchor(undefined)}
            busy={busy}
            setBusy={setBusy}
          />
        </>
      )}
    </>
  );
}
