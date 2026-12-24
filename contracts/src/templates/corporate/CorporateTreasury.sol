// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {SafeERC20} from "@openzeppelin/contracts/token/ERC20/utils/SafeERC20.sol";
import {ReentrancyGuard} from "@openzeppelin/contracts/utils/ReentrancyGuard.sol";
import {ContribTreasury} from "../../sdk/ContribTreasury.sol";
import {ISpendingPolicy, ISpendingTreasury} from "../../sdk/ISpendingPolicy.sol";
import {SingleOwner} from "../governance/SingleOwner.sol";

contract CorporateTreasury is ContribTreasury, ReentrancyGuard, ISpendingTreasury {
    using SafeERC20 for IERC20;

    enum Source {
        Operations,
        Sponsorship
    }

    event Received(address indexed payer, Source source, uint256 amount);
    event Paid(
        address indexed policy,
        uint256 indexed id,
        bytes32 indexed invoice,
        address to,
        uint256 amount
    );

    uint256 public committed;
    ISpendingPolicy public override spendingPolicy;
    mapping(bytes32 => bool) public paid;

    constructor(IERC20 currency, address admin) ContribTreasury(currency, admin) {
        spendingPolicy = new SingleOwner(address(this), address(currency), admin);
    }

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

    function pay(uint256 id, bytes32 invoice, address to, uint256 amount)
        external
        override
        nonReentrant
    {
        require(msg.sender == address(spendingPolicy));
        require(invoice != 0 && !paid[invoice]);
        paid[invoice] = true;
        _pay(to, amount);
        emit Paid(msg.sender, id, invoice, to, amount);
    }

    function _pay(address to, uint256 amount) private {
        require(to != address(0) && to != address(this) && amount > 0 && amount <= available());
        uint256 beforeBalance = asset.balanceOf(to);
        asset.safeTransfer(to, amount);
        require(asset.balanceOf(to) == beforeBalance + amount);
    }
}
