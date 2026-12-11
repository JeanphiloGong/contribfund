import { createPublicClient, createWalletClient, custom, defineChain, getAddress, http, parseAbi, type Address, type EIP1193Provider } from "viem";

declare global { interface Window { ethereum?: EIP1193Provider } }

const chain = defineChain({
  id: 44005, name: "Aevum Testnet",
  nativeCurrency: { name: "tQDAY", symbol: "tQDAY", decimals: 18 },
  rpcUrls: { default: { http: [process.env.NEXT_PUBLIC_AEVUM_RPC_URL ?? "https://rpc-test.qday.info"] } },
});
export const reader = createPublicClient({ chain, transport: http(), pollingInterval: 2000 });
export const explorer = "https://explorer-test.qday.info";
export const shareAbi = parseAbi([
  "function owner() view returns (address)",
  "function issuanceStarted() view returns (bool)",
  "function settlementToken() view returns (address)",
  "function reserve() view returns (uint256)",
  "function balanceOf(address) view returns (uint256)",
  "function deposit(uint256)",
  "function initializeShares(address,uint256)",
  "function issueForContribution(bytes32,address,uint256)",
  "function redeem(uint256)",
]);

export async function wallet(expected?: Address) {
  const provider = window.ethereum;
  if (!provider) throw new Error("请打开支持 EVM 钱包的浏览器。");
  const [address] = await provider.request({method:"eth_requestAccounts"});
  if (!address || (expected && getAddress(address) !== getAddress(expected))) {
    throw new Error("请选择已绑定的钱包。");
  }
  if (Number(await provider.request({method:"eth_chainId"})) !== chain.id) {
    throw new Error("请切换到 Aevum Testnet（44005）。");
  }
  return createWalletClient({account:getAddress(address), chain, transport:custom(provider)});
}

export type Me = {
  user: { userId: string; giteaUserId: string; giteaLogin: string };
  walletBinding: { chainId: number; walletAddress: Address } | null;
};

export async function api<T>(path: string, payload?: unknown, headers?: Record<string,string>): Promise<T> {
  const init: RequestInit = payload === undefined ? { cache:"no-store" } : {
    method:"POST", headers:{"Content-Type":"application/json", ...headers}, body:JSON.stringify(payload),
  };
  const response = await fetch("/api/v1"+path,init);
  if (response.status === 204) return undefined as T;
  const data = await response.json();
  if (!response.ok) throw new Error(data.error?.code ?? "HTTP " + response.status);
  return data as T;
}

export function message(error: unknown) {
  return error instanceof Error ? error.message : String(error);
}
