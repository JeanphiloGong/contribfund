# ContribFund

ContribFund links repository contributions to an on-chain payout. A maintainer creates a repository, funds its tUSD8 reserve, and awards shares after reviewing merged pull requests. A contributor uses their browser wallet to redeem part of the balance. The contract burns the redeemed shares and transfers tUSD8 in one transaction.

## Demo

The public prototype walks through the workflow with sample data. The linked Aevum receipts document a separate browser run against the testnet. [Interactive prototype](https://jeanphilogong.github.io/contribfund/) · [Demo video](https://jeanphilogong.github.io/contribfund/contribfund-demo.mp4)

1. Create a repository in ContribFund and watch its share contract deploy in the background.
2. Deposit tUSD8 and merge two real contributions to the default branch.
3. Review the rules and approve different share amounts for the two PRs.
4. Redeem part of the contributor's balance and show the receipt and the remaining shares.

## Testnet result

ContribFund deployed the repository's share contract on Aevum Testnet (chain ID 44005). The maintainer deposited 5 tUSD8 and issued 3 shares and 1.5 shares for the two PRs. The contributor received 1.2 tUSD8 and retained 3.3 shares after partial redemption. [Aevum redemption receipt](https://explorer-test.qday.info/tx/0x52289d5128141e8f0d37ef9232b1713fbef6541bdd45b2b84c6cf78bcc83c759)

[Source repository](https://github.com/JeanphiloGong/contribfund/tree/release/aevum-submission) · [Run instructions](README.md#aevum-testnet-demo) · [Deployment and transaction evidence](docs/aevum-testnet-deployment.md) · [License](LICENSE)
