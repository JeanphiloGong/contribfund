// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {SafeERC20} from "@openzeppelin/contracts/token/ERC20/utils/SafeERC20.sol";
import {ReentrancyGuard} from "@openzeppelin/contracts/utils/ReentrancyGuard.sol";

contract Exchange is ReentrancyGuard {
    using SafeERC20 for IERC20;
    error InvalidOrder();
    IERC20 public immutable share;
    IERC20 public immutable cash;

    struct Order {
        address seller;
        address buyer;
        uint256 units;
        uint256 cost;
        uint256 expiry;
    }
    uint256 public sequence;
    mapping(uint256 => Order) public orders;
    event Listed(
        uint256 indexed id,
        address indexed seller,
        address indexed buyer,
        uint256 units,
        uint256 cost,
        uint256 expiry
    );
    event Cancelled(uint256 indexed id);
    event Filled(
        uint256 indexed id,
        address indexed seller,
        address indexed buyer,
        uint256 units,
        uint256 cost
    );

    constructor(IERC20 shareToken, IERC20 cashToken) {
        if (
            address(shareToken).code.length == 0 || address(cashToken).code.length == 0
                || shareToken == cashToken
        ) revert InvalidOrder();
        share = shareToken;
        cash = cashToken;
    }

    function list(address buyer, uint256 units, uint256 cost, uint256 expiry)
        external
        nonReentrant
        returns (uint256 id)
    {
        if (
            buyer == address(0) || buyer == msg.sender || units == 0 || cost == 0
                || expiry <= block.timestamp
        ) revert InvalidOrder();
        id = ++sequence;
        orders[id] = Order(msg.sender, buyer, units, cost, expiry);
        emit Listed(id, msg.sender, buyer, units, cost, expiry);
    }

    function cancel(uint256 id) external nonReentrant {
        if (orders[id].seller != msg.sender) revert InvalidOrder();
        delete orders[id];
        emit Cancelled(id);
    }

    function settle(uint256 id) external nonReentrant {
        Order memory order = orders[id];
        if (msg.sender != order.buyer || block.timestamp >= order.expiry) revert InvalidOrder();
        delete orders[id];
        uint256 sellerCashBefore = cash.balanceOf(order.seller);
        uint256 buyerSharesBefore = share.balanceOf(order.buyer);
        cash.safeTransferFrom(order.buyer, order.seller, order.cost);
        share.safeTransferFrom(order.seller, order.buyer, order.units);
        if (
            cash.balanceOf(order.seller) != sellerCashBefore + order.cost
                || share.balanceOf(order.buyer) != buyerSharesBefore + order.units
        ) {
            revert InvalidOrder();
        }
        emit Filled(id, order.seller, order.buyer, order.units, order.cost);
    }
}
