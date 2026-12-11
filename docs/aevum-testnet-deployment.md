# Demo verification

## Aevum Testnet

On December 11, 2026, the maintainer and a contributor signed in through Gitea OAuth and bound their wallets in ContribFund. The app created the demo repository and its separate ContribShare contract. The maintainer funded the reserve and signed share awards for two merged PRs. The contributor then redeemed 1.2 shares from the project page. The Go API, Web app, and Gitea ran in a local demo instance connected to the public Aevum Testnet RPC.

| Item | Value |
| --- | --- |
| Repository | `jean/contribfund-aevum-demo` |
| App revision | `94f7257` |
| Chain ID | 44005 |
| Settlement asset | [tUSD8](https://explorer-test.qday.info/address/0x456569838f1d43009A91ebA4263147Afd7233483) |
| ContribShare | [CFUND contract](https://explorer-test.qday.info/address/0xa9C0C4C7C0A6c7F34Ea7454f2961a48423c7439D) |
| Maintainer | `0xB6e71C3216bb0EB7213f47D792422824A46395c6` |
| Contributor and issuance recipient | `0x371C2abb7C7c95ab36eBCfFDC90F7B1aAD2A9618` |
| Automatic deployment | [Deployment receipt](https://explorer-test.qday.info/tx/0x5359fe622b68bd25c8ba8a171326f3fed33bb969167ae5c89ec6b5136bf29375) |
| ERC-20 approval and deposit | [Approval for 5 tUSD8](https://explorer-test.qday.info/tx/0x36025076450b8628f55819b064c593c0316c471ed9a71c4dc7b35c8784ec2cc6) · [Deposit of 5 tUSD8](https://explorer-test.qday.info/tx/0x1a1b79d603d9e5c2a6edcd3b257709aa4cc31e27dceb73c061d750110fa7bbc6) |
| Partial redemption | [Redemption of 1.2 shares](https://explorer-test.qday.info/tx/0x52289d5128141e8f0d37ef9232b1713fbef6541bdd45b2b84c6cf78bcc83c759) |

Both PRs merged into `main` under rules version 1 with hash `sha256:93820561e1f9a657487273381ac9459969165adc6c3608ab84782bc241b3ab36`.

| Merged PR in the demo Gitea instance | Merge SHA | Contribution ID | Review reason | Shares | Aevum transaction |
| --- | --- | --- | --- | --- | --- |
| #1 Document the Aevum checkout flow | `de2b5968a03deeeca3f50f2f5a3da19b5ca6ba2e` | `0x59ee4936d8f503757fd0f01d6bfc46c7da159da8beed6733cfdb30c8622a4af5` | Documents wallet setup and the end-to-end redemption and receipt checks. | 3 | [Issuance receipt](https://explorer-test.qday.info/tx/0xed60116ff171a23810bcc9cb45de92f6eb916a20dc8914f9f814202bba0b798a) |
| #2 Explain the token deployment status | `b2f2731d235c47210fcb39668a32b40899cc39d4` | `0x84a7b352750e681678c7dc1a73dc8aeb78031af732086814244146d012787418` | Clarifies which actions are available while token deployment is pending. | 1.5 | [Issuance receipt](https://explorer-test.qday.info/tx/0xa6c32036e5baffbf709bec920bfb77d0c05a87af2d39d7cb348ea4972a044323) |

| Balance | Before redemption | After redemption |
| --- | --- | --- |
| Contributor shares | 4.5 CFUND | 3.3 CFUND |
| Contributor stablecoin | 0 tUSD8 | 1.2 tUSD8 |
| Treasury reserve | 5 tUSD8 | 3.8 tUSD8 |

The redemption receipt includes the tUSD8 `Transfer` event for the payment from the share contract to the contributor. The public prototype uses sample data to replay the workflow. [Interactive prototype](https://jeanphilogong.github.io/contribfund/) · [Source revision](https://github.com/JeanphiloGong/contribfund/tree/94f7257c6fa3e76b79638856261830f10352f440)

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
