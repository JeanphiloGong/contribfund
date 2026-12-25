// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {IERC20Metadata} from "@openzeppelin/contracts/token/ERC20/extensions/IERC20Metadata.sol";
import {SafeERC20} from "@openzeppelin/contracts/token/ERC20/utils/SafeERC20.sol";
import {ReentrancyGuard} from "@openzeppelin/contracts/utils/ReentrancyGuard.sol";
import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";

contract SpotBook is Ownable, ReentrancyGuard {
    using SafeERC20 for IERC20;
    IERC20Metadata public immutable share;
    IERC20 public immutable quote;
    bool public open;

    constructor(IERC20Metadata token, IERC20 currency, address reviewer) Ownable(reviewer) {
        require(address(token) != address(currency));
        require(token.decimals() == 6 && IERC20Metadata(address(currency)).decimals() == 6);
        share = token;
        quote = currency;
    }

    event TradingStatus(bool enabled);

    function setOpen(bool enabled) external onlyOwner {
        open = enabled;
        emit TradingStatus(enabled);
    }

    struct Order {
        address trader;
        bool buy;
        uint256 left;
        uint256 price;
        uint256 expiry;
    }
    mapping(uint256 => Order) public orders;
    mapping(address => uint256) public nonce;
    uint256 public count;
    event Placed(
        uint256 indexed id,
        address indexed trader,
        bool buy,
        uint256 lots,
        uint256 price,
        uint256 expiry
    );

    function place(bool buy, uint256 lots, uint256 price, uint256 expiry, uint256 seq)
        external
        nonReentrant
        returns (uint256 id)
    {
        require(open && lots > 0 && price > 0 && expiry > block.timestamp && count < 64);
        require(seq == nonce[msg.sender]++);
        for (uint256 i = 1; i <= count; ++i) {
            Order storage o = orders[i];
            if (o.trader == msg.sender && o.left > 0 && o.expiry > block.timestamp) {
                require(o.buy == buy);
            }
        }
        IERC20 asset = buy ? quote : IERC20(address(share));
        uint256 amount = lots * (buy ? price : 1e6);
        uint256 beforeCash = asset.balanceOf(address(this));
        uint256 beforeUser = asset.balanceOf(msg.sender);
        asset.safeTransferFrom(msg.sender, address(this), amount);
        require(asset.balanceOf(address(this)) == beforeCash + amount);
        require(asset.balanceOf(msg.sender) + amount == beforeUser);
        id = ++count;
        orders[id] = Order(msg.sender, buy, lots, price, expiry);
        emit Placed(id, msg.sender, buy, lots, price, expiry);
    }

    event Refunded(uint256 indexed id, uint256 lots);

    function _pay(IERC20 asset, address to, uint256 n) private {
        uint256 beforeCash = asset.balanceOf(address(this));
        uint256 beforeUser = asset.balanceOf(to);
        asset.safeTransfer(to, n);
        require(asset.balanceOf(address(this)) + n == beforeCash);
        require(asset.balanceOf(to) == beforeUser + n);
    }

    function cancel(uint256 id) external nonReentrant {
        Order storage o = orders[id];
        require(o.left > 0 && (o.trader == msg.sender || block.timestamp >= o.expiry));
        uint256 n = o.left;
        o.left = 0;
        _pay(o.buy ? quote : IERC20(address(share)), o.trader, n * (o.buy ? o.price : 1e6));
        emit Refunded(id, n);
    }

    function best(bool buy) public view returns (uint256 id) {
        for (uint256 i = 1; i <= count; ++i) {
            Order storage o = orders[i];
            if (o.buy != buy || o.left == 0 || o.expiry <= block.timestamp) continue;
            if (id == 0 || (buy ? o.price > orders[id].price : o.price < orders[id].price)) id = i;
        }
    }

    function preview() public view returns (uint256 bid, uint256 ask, uint256 lots, uint256 price) {
        bid = best(true);
        ask = best(false);
        Order storage b = orders[bid];
        Order storage a = orders[ask];
        if (!open || bid == 0 || ask == 0 || b.price < a.price || b.trader == a.trader) {
            return (bid, ask, 0, 0);
        }
        lots = b.left < a.left ? b.left : a.left;
        price = bid < ask ? b.price : a.price;
    }

    event Traded(
        uint256 indexed bid,
        uint256 indexed ask,
        address buyer,
        address seller,
        uint256 lots,
        uint256 price
    );

    function matchOrders(uint256 expectedBid, uint256 expectedAsk) external nonReentrant {
        (uint256 bid, uint256 ask, uint256 n, uint256 price) = preview();
        require(n > 0 && bid == expectedBid && ask == expectedAsk);
        Order storage b = orders[bid];
        Order storage a = orders[ask];
        b.left -= n;
        a.left -= n;
        _pay(IERC20(address(share)), b.trader, n * 1e6);
        _pay(quote, a.trader, n * price);
        if (b.price > price) _pay(quote, b.trader, n * (b.price - price));
        emit Traded(bid, ask, b.trader, a.trader, n, price);
    }
}
