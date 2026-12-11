# Demo verification

Chromium ran the app through Gitea 1.24.6, PostgreSQL 16, and an isolated Anvil chain with chain ID 44005. Two Gitea accounts completed OAuth and signed their wallet bindings. The repository README opened while block production was paused. After a block was mined, the project showed the contract and deployment receipt.

## Local rehearsal

- Repository: `jean/contribfund-mxiac0jm`
- ContribShare: `0xCbDa50C3F64457c53309fd6E983d49473E9F9189`
- Automatic deployment: `0x58a0d1ca511ea1e9ebf36dcf04e7fa3a570c89b3879f5ab82715553138c21e29`
- Deposit of 10 mock tUSD8: `0xda65b0efc9e4ee23aa4f6b10de4847b730eea4f066bcfc1047c918492e4d1e51`

| Merged PR | Merge commit | Shares issued | Issuance receipt |
| --- | --- | --- | --- |
| #1 | `a414ec4feeaca9333f425b0a5c67c80b588ae607` | 3 | `0x459c38880a56a214bb5219fce92d2a3dc1462a2110570ff913e007f698fbf1cd` |
| #2 | `123641e858a7dfdd5866cf91f1a7863bb5d68927` | 1.5 | `0x28a0c2b97636a756351b5f3e1b778d18118e9fafce18778da09581f0a83804ac` |

Partial redemption of 1.2 shares succeeded in `0x85e022e4dead9e84d1a8f55a90631e35090f513970592a05bcbcbd8add718180`. The contributor retained 3.3 shares and received 1.2 mock tUSD8. The treasury balance decreased from 10 to 8.8 mock tUSD8.

## Aevum Testnet publication

The public RPC reported chain ID 44005 and six decimals for the tUSD8 contract listed in the README. A public deployment and transaction receipts are pending.

- [ ] Record the deployed demo URL and the public source revision.
- [ ] Record the Aevum Testnet contract address and the successful automatic deployment and tUSD8 funding receipts.
- [ ] Record both merged PR links, merge SHAs, rules versions and hashes, review reasons, amounts, recipient, and issuance receipts.
- [ ] Record the contributor's redemption receipt, balances before and after, and final treasury balance.
- [ ] Carry the public demo and Aevum Explorer links into the [submission](../SUBMISSION.md).
