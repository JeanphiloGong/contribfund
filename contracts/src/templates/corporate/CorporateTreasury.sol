// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {ContribTreasury} from "../../sdk/ContribTreasury.sol";

contract CorporateTreasury is ContribTreasury {
    constructor(IERC20 currency, address admin) ContribTreasury(currency, admin) {}
}
