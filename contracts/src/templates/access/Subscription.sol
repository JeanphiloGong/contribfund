// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {ISubscription} from "../../sdk/ISubscription.sol";
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {SafeERC20} from "@openzeppelin/contracts/token/ERC20/utils/SafeERC20.sol";
import {ReentrancyGuard} from "@openzeppelin/contracts/utils/ReentrancyGuard.sol";

contract Subscription is ISubscription, ReentrancyGuard {
    using SafeERC20 for IERC20;

    address public immutable paymentToken;
    address public immutable treasury;
    uint256 public immutable price;
    uint256 public immutable duration;

    mapping(address => mapping(bytes32 => bool)) private used;
    mapping(address => uint256) public expiresAt;

    constructor(address token, address receiver, uint256 price_, uint256 duration_) {
        require(token.code.length > 0 && receiver != address(0));
        require(price_ > 0 && duration_ > 0);
        paymentToken = token;
        treasury = receiver;
        price = price_;
        duration = duration_;
    }

    function hasAccess(address buyer) public view returns (bool) {
        return expiresAt[buyer] > block.timestamp;
    }

    function subscribe(bytes32 order) external nonReentrant {
        require(order != bytes32(0) && !used[msg.sender][order]);

        uint256 old = expiresAt[msg.sender];
        expiresAt[msg.sender] = (old > block.timestamp ? old : block.timestamp) + duration;
        used[msg.sender][order] = true;

        IERC20 token = IERC20(paymentToken);
        uint256 beforeCash = token.balanceOf(treasury);
        token.safeTransferFrom(msg.sender, treasury, price);
        require(token.balanceOf(treasury) == beforeCash + price);

        emit Paid(order, msg.sender, price, expiresAt[msg.sender]);
    }
}
