import {
  erc20Abi,
  getAddress,
  parseEventLogs,
  zeroAddress,
  type Hash,
} from "viem";
import { reader } from "@/app/lib/client";
import { fundingABI, type Snapshot } from "./read";
import { call, type Ticket } from "./transaction";

export async function verify(s: Snapshot, t: Ticket, hash: Hash) {
  const tx = await reader.getTransaction({ hash });
  if (
    tx.chainId !== 44005 ||
    getAddress(tx.from) !== s.wallet ||
    tx.nonce !== t.nonce
  )
    throw Error("交易链、签名账户或序号不匹配。");
  if (!tx.blockHash) return "pending";
  const receipt = await reader.getTransactionReceipt({ hash });
  const final = await reader.getBlock({ blockTag: "finalized" });
  if (receipt.blockNumber > final.number) return "confirming";
  if (
    tx.blockHash !== receipt.blockHash ||
    receipt.transactionHash !== hash ||
    (await reader.getBlock({ blockNumber: receipt.blockNumber })).hash !==
      receipt.blockHash
  )
    throw Error("回执不在规范链上，请继续核查。");
  const expected = call(s, t);
  if (
    !tx.to ||
    getAddress(tx.to) !== expected.to ||
    tx.input !== expected.data ||
    tx.value !== 0n
  )
    return "replaced";
  if (receipt.status !== "success") return "reverted";
  const user = s.wallet;
  const matches = (addr: string) =>
    receipt.logs.filter((l) => getAddress(l.address) === addr);
  if (t.step === "approve") {
    const allowance = await reader.readContract({
      address: s.asset,
      abi: erc20Abi,
      functionName: "allowance",
      args: [user, s.token],
      blockNumber: receipt.blockNumber,
    });
    if (allowance < BigInt(t.due)) throw Error("授权额度不足，请到钱包核查。");
    return "approved";
  }
  const purchases = parseEventLogs({
    abi: fundingABI,
    eventName: "Subscribed",
    logs: matches(s.token),
    strict: true,
  });
  const paid = parseEventLogs({
    abi: erc20Abi,
    eventName: "Transfer",
    logs: matches(s.asset),
    strict: true,
  });
  const minted = parseEventLogs({
    abi: erc20Abi,
    eventName: "Transfer",
    logs: matches(s.token),
    strict: true,
  });
  if (
    !purchases.some(
      ({ args: a }) =>
        a.investor === user &&
        a.round === BigInt(t.round) &&
        a.units === BigInt(t.amount) &&
        a.amount === BigInt(t.due),
    ) ||
    !paid.some(
      ({ args: a }) =>
        a.from === user && a.to === s.treasury && a.value === BigInt(t.due),
    ) ||
    !minted.some(
      ({ args: a }) =>
        a.from === zeroAddress && a.to === user && a.value === BigInt(t.amount),
    )
  )
    throw Error("认购、实付与铸造凭证不一致，请核查。");
  return "settled";
}
