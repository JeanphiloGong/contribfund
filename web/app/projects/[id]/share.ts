import { getAddress, parseAbi, type Address } from "viem";
import { api, reader, type Me } from "@/app/lib/client";

export const abi = parseAbi([
  "function owner() view returns (address)",
  "function treasury() view returns (address)",
  "function settlementToken() view returns (address)",
  "function founder() view returns (address)",
  "function initialized() view returns (bool)",
  "function balanceOf(address) view returns (uint256)",
  "function totalSupply() view returns (uint256)",
  "function cumulativeIssued() view returns (uint256)",
  "function maxSupply() view returns (uint256)",
  "function remainingFounder() view returns (uint256)",
  "function remainingRewards() view returns (uint256)",
  "function remainingFunding() view returns (uint256)",
  "function unallocated() view returns (uint256)",
  "function lockedRewards() view returns (uint256)",
  "function configure((uint256 cap,address founder,uint256 initial,uint256 incentive,uint256 funding,uint256 unallocated) p)",
  "function issueFounders()",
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
