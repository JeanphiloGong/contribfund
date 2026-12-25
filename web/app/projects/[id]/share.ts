import { getAddress, parseAbi, type Address } from "viem";
import { api, reader, type Me } from "@/app/lib/client";

export const abi = parseAbi([
  "function owner() view returns (address)",
  "function treasury() view returns (address)",
  "function settlementToken() view returns (address)",
  "function availableQuota(uint8) view returns (uint256)",
  "function changes(uint256) view returns (uint8,uint8,uint256,uint48,uint256,uint256,bool)",
  "function voted(uint256,address) view returns (bool)",
  "function eligibleAt(address,uint48) view returns (uint256)",
  "function outstandingAt(uint48) view returns (uint256)",
  "function proposeChange(uint8,uint8,uint256,string) returns (uint256)",
  "function voteChange(uint256,bool)",
  "function executeChange(uint256)",
  "function founder() view returns (address)",
  "function balanceOf(address) view returns (uint256)",
  "function totalSupply() view returns (uint256)",
  "function cumulativeIssued() view returns (uint256)",
  "function maxSupply() view returns (uint256)",
  "function remainingRewards() view returns (uint256)",
  "function remainingFunding() view returns (uint256)",
  "function unallocated() view returns (uint256)",
  "function lockedRewards() view returns (uint256)",
]);

export async function projectAccount(id: string) {
  const [me, p, chain] = await Promise.all([
    api<Me>("/me"),
    api<{ contract: { status: string; contractAddress: Address | null } }>(
      "/projects/" + encodeURIComponent(id),
    ),
    reader.getChainId(),
  ]);
  const binding = me.walletBinding;
  if (!binding || binding.chainId !== 44005 || chain !== 44005)
    throw Error("请核对绑定地址与 Aevum 测试网。");
  if (p.contract.status !== "deployed" || !p.contract.contractAddress) throw Error("请等待部署确认。");
  return {
    user: me.user.userId,
    account: getAddress(binding.walletAddress),
    address: getAddress(p.contract.contractAddress),
  };
}
