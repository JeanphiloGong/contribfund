import {
  createPublicClient, createWalletClient, custom, defineChain, getAddress, http,
  type Address, type EIP1193Provider,
} from "viem";

declare global {
  interface Window { ethereum?: EIP1193Provider }
}

export const categories = {
  collaboration: "项目协作", contribution: "贡献奖励", governance: "项目治理",
  market: "交易市场", asset: "资产与财务", system: "系统通知",
};

export type InboxPage = {
  byCategory: Partial<Record<keyof typeof categories, number>>;
  projects: { id: string; label: string }[];
  userId: string;
  unread: number;
  through: string | null;
  next: string | null;
  items: {
    id: string;
    category: keyof typeof categories;
    projectId: string | null;
    kind: string;
    resource: string;
    summary: string;
    createdAt: string;
    readAt: string | null;
  }[];
};

export type Me = {
  user: { userId: string; giteaUserId: string; giteaLogin: string };
  walletBinding: { chainId: number; walletAddress: Address; verifiedAt: string } | null;
};

export async function api<T>(path: string, payload?: unknown, headers?: Record<string, string>): Promise<T> {
  const response = await fetch("/api/v1" + path, payload === undefined
    ? { cache: "no-store" }
    : { method: "POST", headers: { "Content-Type": "application/json", ...headers }, body: JSON.stringify(payload) });
  if (response.status === 401) throw new Error("AUTHENTICATION_REQUIRED");
  if (response.status === 204) return undefined as T;
  if (!response.ok) {
    const data = response.headers.get("content-type")?.includes("application/json")
      ? await response.json() : null;
    throw new Error(data?.error?.code ?? "HTTP " + response.status);
  }
  return response.json();
}

const rpc = process.env.NEXT_PUBLIC_AEVUM_RPC_URL;
const chain = defineChain({
  id: 44005,
  name: "Aevum Testnet",
  nativeCurrency: { name: "tQDAY", symbol: "tQDAY", decimals: 18 },
  rpcUrls: { default: { http: rpc ? [rpc] : [] } },
});

export const reader = createPublicClient({ chain, transport: http(rpc), pollingInterval: 2000 });

export async function wallet(expected?: Address) {
  if (!rpc) throw new Error("请先配置 NEXT_PUBLIC_AEVUM_RPC_URL。");
  const provider = window.ethereum;
  if (!provider) throw new Error("请在安装了 EVM 钱包的浏览器中打开此页。");
  const [address] = await provider.request({ method: "eth_requestAccounts" });
  if (!address || (expected && getAddress(address) !== getAddress(expected))) {
    throw new Error("请检查钱包中选择的账户。");
  }
  if (Number(await provider.request({ method: "eth_chainId" })) !== chain.id) {
    throw new Error("请将钱包切换到 Aevum 测试网（44005）。");
  }
  return createWalletClient({ account: getAddress(address), chain, transport: custom(provider) });
}

const errors: Record<string, string> = {
  INDEX_PENDING: "历史实收待核，索引未就绪或区块不一致，请稍后刷新。",
  UNSUPPORTED_FUNDING: "当前项目的合约版本不支持融资记录。",
  NOTIFICATION_NOT_FOUND: "通知已失效或账户已变更，请刷新。",
  INVALID_NOTIFICATION: "请刷新后重新选择通知。",
  INVALID_FILTER: "筛选条件无效，请重新打开通知中心。",
  PROJECT_NAME_TAKEN: "此仓库名已被占用，请更换名称。",
  IDEMPOTENCY_KEY_REUSED: "请求键与原提交不符，请核对已有项目。",
  PROJECT_NOT_FOUND: "项目不存在或当前账户无权访问。",
  WALLET_BINDING_REQUIRED: "请先绑定测试网钱包。",
  INVALID_ALLOCATION: "请核对初始分配和发行上限。",
  INVALID_PROJECT_INPUT: "请检查仓库名称和简介。",
  AUTHENTICATION_REQUIRED: "登录已过期，请重新登录。",
  ORIGIN_DENIED: "站点来源未获授权，请检查 WEB_ORIGIN。",
  SIGNATURE_INVALID: "签名与绑定请求不符，请重新签名。",
  NONCE_EXPIRED: "签名请求已过期，请重试。",
  NONCE_ALREADY_USED: "签名请求已使用，请刷新页面。",
  WALLET_ALREADY_BOUND: "账户或地址已有绑定，请刷新页面核对。",
  INTERNAL_ERROR: "服务暂时不可用，请稍后重试。",
};

export function message(error: unknown) {
  if (error && typeof error === "object" && "code" in error && error.code === 4001) {
    return "已取消钱包请求，可以重新尝试。";
  }
  if (error instanceof TypeError) return "网络连接失败，请重试。";
  if (error instanceof Error) return errors[error.message] ?? error.message;
  return "请求失败，请重试。";
}
