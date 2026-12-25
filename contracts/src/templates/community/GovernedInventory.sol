// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {SafeERC20} from "@openzeppelin/contracts/token/ERC20/utils/SafeERC20.sol";
import {SafeCast} from "@openzeppelin/contracts/utils/math/SafeCast.sol";
import {Checkpoints} from "@openzeppelin/contracts/utils/structs/Checkpoints.sol";
import {ContribShare} from "../../sdk/ContribShare.sol";
import {ContribRewardShare} from "../../sdk/ContribRewardShare.sol";
import {ContribTreasury} from "../../sdk/ContribTreasury.sol";

contract CommunityTreasury is ContribTreasury {
    using SafeERC20 for IERC20;

    constructor(IERC20 currency) ContribTreasury(currency, msg.sender) {
        require(address(currency).code.length > 0);
    }

    function pay(address recipient, uint256 amount) external onlyOwner {
        uint256 beforeVault = asset.balanceOf(address(this));
        uint256 beforeRecipient = asset.balanceOf(recipient);
        asset.safeTransfer(recipient, amount);
        require(asset.balanceOf(address(this)) + amount == beforeVault);
        require(asset.balanceOf(recipient) == beforeRecipient + amount);
    }
}

abstract contract GovernedInventory is ContribRewardShare {
    using Checkpoints for Checkpoints.Trace208;

    enum Action {
        Pay,
        Grant,
        Refill,
        List,
        Admit,
        Remove
    }
    enum Pool {
        Development,
        Partnership,
        Maintenance
    }

    struct Proposal {
        Action action;
        address recipient;
        uint256 amount;
        Pool pool;
        address factory;
        uint48 height;
        uint256 closes;
        uint256 yes;
        bool executed;
    }

    CommunityTreasury public immutable treasury;
    uint256 public remainingRewards;
    mapping(Pool => uint256) public reserves;
    Checkpoints.Trace208 internal electorate;
    uint256 public proposalCount;
    mapping(uint256 => Proposal) public proposals;
    mapping(uint256 => mapping(address => bool)) public voted;
    mapping(address => mapping(uint256 => uint256)) public listingDecisions;

    event Proposed(
        uint256 indexed id,
        Action action,
        address recipient,
        uint256 amount,
        Pool pool,
        address factory,
        uint48 height,
        uint256 closes
    );
    event Voted(uint256 indexed id, address indexed voter, bool support, uint256 weight);
    event Executed(uint256 indexed id);

    constructor(string memory label, string memory ticker, address admin, IERC20 currency)
        ContribShare(label, ticker, 6, admin)
    {
        treasury = new CommunityTreasury(currency);
    }

    function _rewardCapacity(address recipient) internal view override returns (uint256) {
        require(recipient != address(treasury));
        return remainingRewards;
    }

    function _deliverReward(address recipient, uint256 amount) internal override {
        remainingRewards -= amount;
        _transfer(address(this), recipient, amount);
    }

    function _update(address from, address to, uint256 amount) internal virtual override {
        require(to != address(treasury) && (from == address(0) || to != address(this)));
        super._update(from, to, amount);
    }

    function votesAt(address account, uint48 height) public view virtual returns (uint256);

    function proposePayment(address recipient, uint256 amount) external returns (uint256) {
        require(amount > 0 && amount <= treasury.asset().balanceOf(address(treasury)));
        return _propose(Action.Pay, recipient, amount, Pool.Development, address(0));
    }

    function proposeGrant(Pool pool, address recipient, uint256 amount) external returns (uint256) {
        require(amount > 0 && amount <= reserves[pool]);
        return _propose(Action.Grant, recipient, amount, pool, address(0));
    }

    function proposeRefill(Pool pool, uint256 amount) external returns (uint256) {
        require(amount > 0 && amount <= reserves[pool]);
        return _propose(Action.Refill, address(this), amount, pool, address(0));
    }

    /// A zero executor revokes an earlier mandate for this factory and request number.
    function proposeListing(address factory, uint256 number, address executor)
        external
        returns (uint256)
    {
        require(factory.code.length > 0 && number != 0);
        return _propose(Action.List, executor, number, Pool.Development, factory);
    }

    function canList(address factory, uint256 number, address executor)
        external
        view
        returns (bool)
    {
        uint256 id = listingDecisions[factory][number];
        return executor != address(0) && proposals[id].recipient == executor;
    }

    function _propose(Action action, address recipient, uint256 amount, Pool pool, address factory)
        internal
        returns (uint256 id)
    {
        require(action == Action.List || recipient != address(0));
        require(recipient != address(treasury));
        require(action == Action.Refill || recipient != address(this));
        uint48 height = SafeCast.toUint48(block.number - 1);
        require(votesAt(msg.sender, height) > 0);
        id = ++proposalCount;
        uint256 closes = block.timestamp + 1 days;
        proposals[id] = Proposal(action, recipient, amount, pool, factory, height, closes, 0, false);
        emit Proposed(id, action, recipient, amount, pool, factory, height, closes);
    }

    function vote(uint256 id, bool support) external {
        Proposal storage p = proposals[id];
        require(block.timestamp < p.closes && !voted[id][msg.sender]);
        uint256 weight = votesAt(msg.sender, p.height);
        require(weight > 0);
        voted[id][msg.sender] = true;
        if (support) p.yes += weight;
        emit Voted(id, msg.sender, support, weight);
    }

    function execute(uint256 id) external {
        Proposal storage p = proposals[id];
        require(p.closes != 0 && !p.executed && block.timestamp >= p.closes + 1 days);
        require(p.yes > electorate.upperLookupRecent(p.height) / 2);
        p.executed = true;
        if (p.action == Action.Pay) {
            treasury.pay(p.recipient, p.amount);
        } else if (p.action == Action.List) {
            // For a listing, amount stores the factory request number.
            require(id > listingDecisions[p.factory][p.amount]);
            listingDecisions[p.factory][p.amount] = id;
        } else if (p.action == Action.Grant || p.action == Action.Refill) {
            reserves[p.pool] -= p.amount;
            if (p.action == Action.Refill) remainingRewards += p.amount;
            else _transfer(address(this), p.recipient, p.amount);
        } else {
            _changeMember(p.recipient, p.action == Action.Admit);
        }
        emit Executed(id);
    }

    function _changeMember(address, bool) internal virtual {
        revert();
    }
}
