import type { NextConfig } from "next";

const config: NextConfig = {
  devIndicators: false,
  async rewrites() {
    const origin = process.env.CONTRIBFUND_API_ORIGIN;
    if (!origin) throw new Error("请在 web/.env.local 设置 CONTRIBFUND_API_ORIGIN");
    return [{ source: "/api/v1/:path*", destination: new URL("/api/v1/:path*", origin).href }];
  },
};

export default config;
