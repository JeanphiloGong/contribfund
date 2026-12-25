import { getAddress, parseAbiItem } from "viem";
import { reader } from "@/app/lib/client";
import { abi, projectAccount } from "../share";

export const pools = ["未分配额度", "贡献激励池", "融资额度"];

export async function readPlan(id: string) {
  const project = await projectAccount(id);
  const { address, account } = project;
  const block = await reader.getBlock();
  const at = { address, abi, blockNumber: block.number } as const;
  const [owner, balances, events] = await Promise.all([
    reader.readContract({ ...at, functionName: "owner" }),
    Promise.all(pools.map((_, i) =>
      reader.readContract({ ...at, functionName: "availableQuota", args: [i] }))),
    reader.getLogs({
      address, fromBlock: 0n, toBlock: block.number, strict: true,
      event: parseAbiItem("event Proposed(uint256 indexed id,uint8 source,uint8 target,uint256 amount,string purpose,uint48 height,uint256 closes)"),
    }),
  ]);
  const changes = await Promise.all(events.reverse().map(async ({ args: { id, purpose } }) => {
    const [source, target, amount, height, closes, yes, executed] =
      await reader.readContract({ ...at, functionName: "changes", args: [id] });
    const [supply, weight, voted] = await Promise.all([
      reader.readContract({ ...at, functionName: "outstandingAt", args: [height] }),
      reader.readContract({ ...at, functionName: "eligibleAt", args: [account, height] }),
      reader.readContract({ ...at, functionName: "voted", args: [id, account] }),
    ]);
    return { id, purpose, source, target, amount, height, closes, yes, executed, supply, weight, voted };
  }));
  if ((await reader.getBlock({ blockNumber: block.number })).hash !== block.hash)
    throw Error("区块已变化，请刷新。");
  return { ...project, balances, changes, isOwner: getAddress(owner) === account, now: block.timestamp };
}

export type Plan = Awaited<ReturnType<typeof readPlan>>;
