import type { ReactNode } from "react";
import Link from "next/link";
import "./globals.css";

export default function Layout({ children }: { children: ReactNode }) {
  return <html lang="zh"><body>
    <header><Link href="/">ContribFund</Link><nav>
      <Link href="/projects/new">创建仓库</Link><Link href="/settings/wallet">钱包</Link>
    </nav></header>
    <main>{children}</main>
  </body></html>;
}
