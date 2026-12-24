// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {SafeERC20} from "@openzeppelin/contracts/token/ERC20/utils/SafeERC20.sol";
import {ReentrancyGuard} from "@openzeppelin/contracts/utils/ReentrancyGuard.sol";
import {ContribTreasury} from "../../sdk/ContribTreasury.sol";

contract CorporateTreasury is ContribTreasury, ReentrancyGuard {
    using SafeERC20 for IERC20;

    enum Source {
        Operations,
        Sponsorship
    }

    event Received(address indexed payer, Source source, uint256 amount);

    uint256 public committed;

    constructor(IERC20 currency, address admin) ContribTreasury(currency, admin) {}

    function available() public view returns (uint256) {
        return asset.balanceOf(address(this)) - committed;
    }

    function receiveIncome(Source source, uint256 amount) external nonReentrant {
        require(amount > 0);
        uint256 beforeBalance = asset.balanceOf(address(this));
        asset.safeTransferFrom(msg.sender, address(this), amount);
        require(asset.balanceOf(address(this)) == beforeBalance + amount);
        emit Received(msg.sender, source, amount);
    }
}
