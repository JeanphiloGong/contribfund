// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {ILifetime} from "../../sdk/ILifetime.sol";
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {SafeERC20} from "@openzeppelin/contracts/token/ERC20/utils/SafeERC20.sol";
import {ReentrancyGuard} from "@openzeppelin/contracts/utils/ReentrancyGuard.sol";

contract Lifetime is ILifetime, ReentrancyGuard {
    using SafeERC20 for IERC20;

    address public immutable paymentToken;
    address public immutable treasury;
    uint256 public immutable price;

    mapping(address => mapping(bytes32 => bool)) private used;
    mapping(address => bool) public hasAccess;

    constructor(address token, address receiver, uint256 price_) {
        require(token.code.length > 0 && receiver != address(0));
        require(price_ > 0);
        paymentToken = token;
        treasury = receiver;
        price = price_;
    }

    function purchase(bytes32 order) external nonReentrant {
        require(order != bytes32(0) && !used[msg.sender][order]);
        require(!hasAccess[msg.sender]);
        used[msg.sender][order] = true;
        hasAccess[msg.sender] = true;

        IERC20 token = IERC20(paymentToken);
        uint256 beforeCash = token.balanceOf(treasury);
        token.safeTransferFrom(msg.sender, treasury, price);
        require(token.balanceOf(treasury) == beforeCash + price);

        emit Paid(order, msg.sender, price, 0);
    }
}
