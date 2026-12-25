import {
  encodeFunctionData,
  erc20Abi,
  getAddress,
  type Hash,
  type Address,
} from "viem";
import { reader, wallet } from "@/app/lib/client";
import { snapshot, fundingABI, type Snapshot } from "./read";
import { cost } from "./quote";

export type Ticket = {
  step: "approve" | "subscribe";
  round: string;
  amount: string;
  due: string;
  price: string;
  deadline: string;
  nonce: number;
  hash?: Hash;
  authorization?: Hash;
};

export function call(s: Snapshot, t: Ticket): { to: Address; data: Hash } {
  if (t.step === "approve")
    return {
      to: s.asset,
      data: encodeFunctionData({
        abi: erc20Abi,
        functionName: "approve",
        args: [s.token, BigInt(t.due)],
      }),
    };
  return {
    to: s.token,
    data: encodeFunctionData({
      abi: fundingABI,
      functionName: "subscribe",
      args: [
        BigInt(t.round),
        BigInt(t.amount),
        BigInt(t.due),
        BigInt(t.deadline),
      ],
    }),
  };
}

export async function submit(
  s: Snapshot,
  amount: bigint,
  deadline: bigint,
  save: (ticket: Ticket) => void,
  authorization?: Hash,
) {
  if (!s.wallet || !s.personal || !s.eligible)
    throw Error("请核对测试资格和钱包绑定。");
  const account = s.wallet;
  const client = await wallet(account);
  const latest = await snapshot(s.projectId, "latest");
  const due = cost(amount, s.price);
  const step = s.personal.allowance < due ? "approve" : "subscribe";
  const p = latest.personal;
  if (
    !p ||
    !latest.eligible ||
    latest.userId !== s.userId ||
    latest.wallet !== account ||
    latest.deployment !== s.deployment ||
    latest.asset !== s.asset ||
    latest.token !== s.token ||
    latest.treasury !== s.treasury ||
    latest.round !== s.round ||
    latest.price !== s.price ||
    latest.closes !== s.closes ||
    latest.state !== "认购中" ||
    latest.now >= deadline ||
    deadline > latest.closes ||
    amount <= 0n ||
    amount > latest.left ||
    due > p.balance ||
    p.allowance < due !== (step === "approve")
  )
    throw Error("身份、额度或条款已变化，或报价已到期。请刷新后重新核对。");
  const nonce = await reader.getTransactionCount({
    address: account,
    blockTag: "pending",
  });
  const t: Ticket = {
    step,
    round: String(s.round),
    price: String(s.price),
    amount: String(amount),
    due: String(due),
    deadline: String(deadline),
    nonce,
    authorization,
  };
  const request = { account, ...call(s, t) };
  const [simulation, gas, price] = await Promise.all([
    reader.call(request),
    reader.estimateGas(request),
    reader.getGasPrice(),
  ]);
  if (step === "approve" && BigInt(simulation.data ?? "0") !== 1n)
    throw Error("结算币不支持本次授权。");
  if (gas * price > p.gas) throw Error("网络费余额不足。");
  if (
    (await client.getChainId()) !== 44005 ||
    getAddress((await client.getAddresses())[0]) !== account
  )
    throw Error("钱包或网络已切换。");
  save(t);
  const hash = await client.sendTransaction({ ...request, nonce });
  save({ ...t, hash });
  return hash;
}
