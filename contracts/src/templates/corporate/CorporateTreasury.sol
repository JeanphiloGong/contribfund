// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {SafeERC20} from "@openzeppelin/contracts/token/ERC20/utils/SafeERC20.sol";
import {ReentrancyGuard} from "@openzeppelin/contracts/utils/ReentrancyGuard.sol";
import {ContribTreasury} from "../../sdk/ContribTreasury.sol";

contract CorporateTreasury is ContribTreasury, ReentrancyGuard {
    using SafeERC20 for IERC20;

    uint256 public committed;

    constructor(IERC20 currency, address admin) ContribTreasury(currency, admin) {}

    function available() public view returns (uint256) {
        return asset.balanceOf(address(this)) - committed;
    }
}
