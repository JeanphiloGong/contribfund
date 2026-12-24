// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";
import {Ownable2Step} from "@openzeppelin/contracts/access/Ownable2Step.sol";

abstract contract ContribTreasury is Ownable2Step {
    IERC20 public immutable asset;
    IERC20 public immutable share;

    constructor(IERC20 currency, address admin) Ownable(admin) {
        asset = currency;
        share = IERC20(msg.sender);
    }
}
