import { InboxProvider } from "./notifications/inbox";
import type { ReactNode } from "react";
import { ThemeProvider } from "next-themes";
import { Header } from "@/components/layout/header";
import "./globals.css";

export const metadata = { title: "ContribFund" };

export default function Layout({ children }: { children: ReactNode }) {
  return (
    <html lang="zh-CN" suppressHydrationWarning>
      <body>
        <ThemeProvider attribute="class" defaultTheme="system" enableSystem disableTransitionOnChange>
          <InboxProvider>
            <Header />
            <main>{children}</main>
          </InboxProvider>
        </ThemeProvider>
      </body>
    </html>
  );
}
