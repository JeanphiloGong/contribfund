import Link from "next/link";

export default function Home() {
  return <><h1>ContribFund</h1><p>为代码仓库发行可兑换的贡献份额。</p>
    <div className="row"><a href="/api/v1/auth/gitea/start?returnTo=%2Fprojects%2Fnew">登录</a>
    <Link href="/projects/new">创建仓库</Link><a href="/demo.html">交互演示</a></div></>;
}
