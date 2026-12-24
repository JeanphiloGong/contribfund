import type { FileDiffMetadata } from "@pierre/diffs";
import { FileDiff } from "@pierre/diffs/react";
import { useTheme } from "next-themes";
import { useState } from "react";
import { Button } from "@/components/ui/button";

export function DiffView({ file }: { file: FileDiffMetadata }) {
  const [style, setStyle] = useState<"unified" | "split">("unified");
  const { resolvedTheme } = useTheme();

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
    </>
  );
}
