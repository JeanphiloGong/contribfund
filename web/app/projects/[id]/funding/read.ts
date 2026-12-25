import {
  formatUnits,
  getAddress,
  parseAbi,
  erc20Abi,
  type Address,
  type Hash,
} from "viem";
import { api, reader } from "@/app/lib/client";
import { abi } from "../share";

export const fundingABI = parseAbi([
  "function round() view returns (uint256)",
  "function roundLeft() view returns (uint256)",
  "function price() view returns (uint256)",
  "function closes() view returns (uint256)",
  "function outstanding() view returns (uint256)",
  "function share() view returns (address)",
  "function asset() view returns (address)",
  "event Offered(uint256 indexed round,uint256 units,uint256 price,uint256 closes)",
  "event Subscribed(uint256 indexed round,address indexed investor,uint256 units,uint256 amount)",
  "function subscribe(uint256 revision,uint256 units,uint256 maxCost,uint256 deadline)",
]);

export const units = (v: bigint) => formatUnits(v, 6);
export const timeText = (v: bigint) =>
  new Date(Number(v) * 1000).toLocaleString("zh-CN");
export const percentage = (v: bigint, total: bigint) =>
  total ? formatUnits((v * 1000000n + total / 2n) / total, 4) + "%" : "—";

type Project = {
  projectId: string;
  userId: string;
  chainId: number;
  status: string;
  eligible: boolean;
  wallet: Address | null;
  token: Address;
  treasury: Address;
  asset: Address;
  deployment: Hash;
  version: string;
};
export async function project(id: string) {
  const p = await api<Project>(
    "/projects/" + encodeURIComponent(id) + "/funding",
  );
  if (p.status === "unsupported")
    throw Error("这个部署版本不支持当前认购入口。");
  if (p.status !== "deployed") throw Error("项目尚未完成部署。");
  if (
    p.projectId !== id ||
    p.chainId !== 44005 ||
    (await reader.getChainId()) !== 44005
  )
    throw Error("项目或链不匹配，请切回 Aevum 44005。");
  return {
    ...p,
    asset: getAddress(p.asset),
    token: getAddress(p.token),
    treasury: getAddress(p.treasury),
    wallet: p.wallet ? getAddress(p.wallet) : null,
  };
}

export async function snapshot(
  id: string,
  tag: "latest" | "finalized" = "finalized",
) {
  const p = await project(id);
  const { wallet, token, asset, treasury } = p;
  const [block, receipt] = await Promise.all([
    reader.getBlock({ blockTag: tag }),
    reader.getTransactionReceipt({ hash: p.deployment }),
  ]);
  if (
    receipt.status !== "success" ||
    receipt.contractAddress?.toLowerCase() !== token.toLowerCase() ||
    receipt.blockNumber > block.number ||
    (await reader.getBlock({ blockNumber: receipt.blockNumber })).hash !==
      receipt.blockHash
  )
    throw Error("部署凭证与当前链不一致。");
  const at = { address: token, blockNumber: block.number };
  const roundAt = { ...at, abi: fundingABI };
  const u = { ...at, abi: erc20Abi, address: asset };
  const [
    P,
    T,
    U,
    settlement,
    decimals,
    shareDecimals,
    symbol,
    round,
    left,
    price,
    closes,
    outstanding,
    supply,
    remaining,
    free,
    cash,
    personal,
  ] = await Promise.all([
    reader.readContract({
      ...roundAt,
      address: treasury,
      functionName: "share",
    }),
    reader.readContract({ ...at, abi, functionName: "treasury" }),
    reader.readContract({
      ...roundAt,
      address: treasury,
      functionName: "asset",
    }),
    reader.readContract({ ...at, abi, functionName: "settlementToken" }),
    reader.readContract({ ...u, functionName: "decimals" }),
    reader.readContract({ ...at, abi: erc20Abi, functionName: "decimals" }),
    reader.readContract({ ...at, abi: erc20Abi, functionName: "symbol" }),
    reader.readContract({ ...roundAt, functionName: "round" }),
    reader.readContract({ ...roundAt, functionName: "roundLeft" }),
    reader.readContract({ ...roundAt, functionName: "price" }),
    reader.readContract({ ...roundAt, functionName: "closes" }),
    reader.readContract({ ...roundAt, functionName: "outstanding" }),
    reader.readContract({ ...at, abi, functionName: "totalSupply" }),
    reader.readContract({ ...at, abi, functionName: "remainingFunding" }),
    reader.readContract({
      ...at,
      abi,
      functionName: "availableQuota",
      args: [2],
    }),
    reader.readContract({ ...u, functionName: "balanceOf", args: [treasury] }),
    wallet
      ? Promise.all([
          reader.readContract({
            ...at,
            abi,
            functionName: "balanceOf",
            args: [wallet],
          }),
          reader.readContract({
            ...u,
            functionName: "balanceOf",
            args: [wallet],
          }),
          reader.readContract({
            ...u,
            functionName: "allowance",
            args: [wallet, token],
          }),
          reader.getBalance({ address: wallet, blockNumber: block.number }),
        ]).then(([holding, balance, allowance, gas]) => ({
          holding,
          balance,
          allowance,
          gas,
        }))
      : null,
  ]);
  if (
    getAddress(P) !== token ||
    getAddress(T) !== treasury ||
    getAddress(U) !== asset ||
    getAddress(settlement) !== asset ||
    decimals !== 6 ||
    shareDecimals !== 6
  )
    throw Error("份额、金库、结算币或精度与登记不符。");
  let cap = 0n;
  if (round > 0n) {
    const offers = await reader.getLogs({
      address: token,
      event: fundingABI.find((x) => x.name === "Offered")!,
      args: { round },
      fromBlock: receipt.blockNumber,
      toBlock: block.number,
      strict: true,
    });
    if (offers.length !== 1) throw Error("开轮事件尚未同步完整，请稍后重试。");
    const offer = offers[0];
    if (
      (await reader.getBlock({ blockNumber: offer.blockNumber })).hash !==
        offer.blockHash ||
      offer.args.price !== price ||
      offer.args.closes !== closes ||
      offer.args.units < left ||
      !price
    )
      throw Error("开轮条款不匹配。");
    cap = offer.args.units;
  }
  if (
    (await reader.getBlock({ blockNumber: block.number })).hash !== block.hash
  )
    throw Error("区块已变化，请刷新。");
  const state = !round
    ? "尚未开轮"
    : !left
      ? "已售罄"
      : block.timestamp >= closes
        ? "已截止"
        : "认购中";
  return {
    ...p,
    block: block.number,
    now: block.timestamp,
    state,
    symbol,
    round,
    left,
    cap,
    price,
    closes,
    outstanding,
    supply,
    remaining,
    free,
    cash,
    personal,
  };
}
export type Snapshot = Awaited<ReturnType<typeof snapshot>>;
