// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {SafeERC20} from "@openzeppelin/contracts/token/ERC20/utils/SafeERC20.sol";
import {ReentrancyGuard} from "@openzeppelin/contracts/utils/ReentrancyGuard.sol";
import {Math} from "@openzeppelin/contracts/utils/math/Math.sol";
import {Checkpoints} from "@openzeppelin/contracts/utils/structs/Checkpoints.sol";
import {SafeCast} from "@openzeppelin/contracts/utils/math/SafeCast.sol";
import {ECDSA} from "@openzeppelin/contracts/utils/cryptography/ECDSA.sol";
import {MessageHashUtils} from "@openzeppelin/contracts/utils/cryptography/MessageHashUtils.sol";
import {ContribShare} from "../../sdk/ContribShare.sol";
import {ContribRewardShare} from "../../sdk/ContribRewardShare.sol";
import {CorporateTreasury} from "./CorporateTreasury.sol";

contract Corporate is ContribRewardShare, ReentrancyGuard {
    using SafeERC20 for IERC20;

    error InvalidInput();
    CorporateTreasury public immutable treasury;
    IERC20 public immutable settlementToken;
    address public immutable founder;
    uint256 public immutable maxSupply;
    uint256 public cumulativeIssued;
    uint256 public remainingRewards;
    uint256 public rewardStock;
    uint256 public remainingFunding;
    uint256 public unallocated;

    struct Plan {
        uint256 cap;
        uint256 initial;
        uint256 incentive;
        uint256 funding;
        uint256 unallocated;
    }

    event Retired(uint256 amount);
    event Configured(address indexed founder, uint256 cap);

    constructor(
        string memory name_,
        string memory symbol_,
        address asset,
        address admin,
        Plan memory p,
        bytes memory signature
    ) ContribShare(name_, symbol_, 6, admin) {
        if (
            asset.code.length == 0 || p.cap > type(uint208).max || p.initial == 0
                || p.incentive == 0 || p.initial + p.incentive + p.funding + p.unallocated != p.cap
        ) revert InvalidInput();

        if (msg.sender != admin) {
            bytes32 domain = keccak256(
                abi.encode(
                    keccak256(
                        "EIP712Domain(string name,string version,uint256 chainId,address verifyingContract)"
                    ),
                    keccak256("ContribFund"),
                    keccak256("1"),
                    block.chainid,
                    msg.sender
                )
            );
            bytes32 planHash = keccak256(
                abi.encode(
                    keccak256(
                        "Plan(string name,string symbol,address asset,address founder,uint256 cap,uint256 initial,uint256 incentive,uint256 funding,uint256 unallocated)"
                    ),
                    keccak256(bytes(name_)),
                    keccak256(bytes(symbol_)),
                    asset,
                    admin,
                    p
                )
            );
            if (
                ECDSA.recover(MessageHashUtils.toTypedDataHash(domain, planHash), signature)
                    != admin
            ) revert InvalidInput();
        }
        settlementToken = IERC20(asset);
        treasury = new CorporateTreasury(settlementToken, admin);
        founder = admin;
        maxSupply = p.cap;
        remainingRewards = p.incentive;
        remainingFunding = p.funding;
        unallocated = p.unallocated;
        emit Configured(admin, p.cap);
        _issue(admin, p.initial);
    }

    function _issue(address to, uint256 amount) private {
        if (amount == 0 || cumulativeIssued + amount > maxSupply) revert InvalidInput();
        cumulativeIssued += amount;
        _mint(to, amount);
    }

    function _rewardCapacity(address recipient) internal view override returns (uint256) {
        if (recipient == address(treasury)) revert InvalidInput();
        return remainingRewards + rewardStock;
    }

    function _deliverReward(address recipient, uint256 amount) internal override {
        uint256 fromStock = Math.min(amount, rewardStock);
        if (fromStock > 0) {
            rewardStock -= fromStock;
            _transfer(address(treasury), recipient, fromStock);
        }
        uint256 issuance = amount - fromStock;
        if (issuance > 0) {
            remainingRewards -= issuance;
            _issue(recipient, issuance);
        }
    }

    using Checkpoints for Checkpoints.Trace208;
    mapping(address => Checkpoints.Trace208) private positions;
    Checkpoints.Trace208 private circulation;

    function outstanding() public view returns (uint256) {
        return totalSupply() - balanceOf(address(treasury));
    }

    function retire(uint256 units) external onlyOwner {
        if (units == 0 || units > availableQuota(Pool.TreasuryStock)) revert InvalidInput();
        _burn(address(treasury), units);
        emit Retired(units);
    }

    function _update(address from, address to, uint256 amount) internal override {
        if (to == address(this) || (to == address(treasury) && msg.sender != address(treasury))) {
            revert InvalidInput();
        }
        super._update(from, to, amount);
        uint48 height = SafeCast.toUint48(block.number);
        if (from != address(0)) positions[from].push(height, SafeCast.toUint208(balanceOf(from)));
        if (to != address(0)) positions[to].push(height, SafeCast.toUint208(balanceOf(to)));
        circulation.push(height, SafeCast.toUint208(outstanding()));
    }

    function eligibleAt(address who, uint48 height) public view returns (uint256) {
        if (height >= block.number) revert InvalidInput();
        if (who == address(treasury)) return 0;
        return positions[who].upperLookup(height);
    }

    function outstandingAt(uint48 height) public view returns (uint256) {
        if (height >= block.number) revert InvalidInput();
        return circulation.upperLookup(height);
    }

    enum Pool {
        Unallocated,
        Rewards,
        Funding,
        TreasuryStock
    }

    struct Change {
        Pool source;
        Pool target;
        uint256 amount;
        uint48 height;
        uint256 closes;
        uint256 yes;
        bool executed;
    }

    uint256 public changeCount;
    mapping(uint256 => Change) public changes;
    mapping(uint256 => mapping(address => bool)) public voted;
    event Proposed(
        uint256 indexed id,
        Pool source,
        Pool target,
        uint256 amount,
        string purpose,
        uint48 height,
        uint256 closes
    );
    event Voted(uint256 indexed id, address indexed voter, bool support, uint256 weight);
    event Reallocated(uint256 indexed id, Pool source, Pool target, uint256 amount);

    struct RoundTerms {
        uint256 number;
        uint256 units;
        uint256 unitPrice;
        uint256 end;
    }

    mapping(uint256 => RoundTerms) public roundTerms;
    uint256 public round;
    uint256 public roundLeft;
    uint256 public price;
    uint256 public closes;

    event RoundProposed(
        uint256 indexed id,
        uint256 indexed number,
        uint256 units,
        uint256 unitPrice,
        uint256 end,
        uint48 height,
        uint256 voteEnd
    );
    event Offered(uint256 indexed round, uint256 units, uint256 price, uint256 closes);

    event Subscribed(
        uint256 indexed round, address indexed investor, uint256 units, uint256 amount
    );

    function availableQuota(Pool source) public view returns (uint256) {
        if (source == Pool.TreasuryStock) return balanceOf(address(treasury)) - rewardStock;
        if (source == Pool.Rewards) {
            // Only locks not covered by approved stock encumber unissued quota.
            return Math.min(remainingRewards, remainingRewards + rewardStock - lockedRewards);
        }
        if (source == Pool.Funding) {
            return remainingFunding - (block.timestamp < closes ? roundLeft : 0);
        }
        return unallocated;
    }

    function proposeChange(Pool source, Pool target, uint256 amount, string calldata purpose)
        external
        onlyOwner
        returns (uint256 id)
    {
        uint48 height = SafeCast.toUint48(block.number - 1);
        if (
            source == target || target == Pool.TreasuryStock
                || (source == Pool.TreasuryStock && target != Pool.Rewards) || amount == 0
                || amount > availableQuota(source) || bytes(purpose).length == 0
                || outstandingAt(height) == 0
        ) revert InvalidInput();
        id = ++changeCount;
        uint256 voteEnd = block.timestamp + 1 days;
        changes[id] = Change(source, target, amount, height, voteEnd, 0, false);
        emit Proposed(id, source, target, amount, purpose, height, voteEnd);
    }

    function voteChange(uint256 id, bool support) external {
        Change storage p = changes[id];
        if (block.timestamp >= p.closes || voted[id][msg.sender]) revert InvalidInput();
        uint256 weight = eligibleAt(msg.sender, p.height);
        if (weight == 0) revert InvalidInput();
        voted[id][msg.sender] = true;
        if (support) p.yes += weight;
        emit Voted(id, msg.sender, support, weight);
    }

    function executeChange(uint256 id) external {
        Change storage p = changes[id];
        // Compare products so fractional voting thresholds never round down.
        if (
            p.closes == 0 || p.executed || block.timestamp < p.closes + 1 days
                || p.yes * 3 < outstandingAt(p.height) * 2
        ) revert InvalidInput();
        p.executed = true;
        // Only financing proposals have a nonzero round number.
        RoundTerms storage terms = roundTerms[id];
        if (terms.number != 0) {
            _openRound(terms);
            return;
        }
        if (p.amount > availableQuota(p.source)) revert InsufficientAllocation();
        if (p.source == Pool.TreasuryStock) {
            rewardStock += p.amount;
            emit Reallocated(id, p.source, p.target, p.amount);
            return;
        }
        if (p.source == Pool.Rewards) remainingRewards -= p.amount;
        else if (p.source == Pool.Funding) remainingFunding -= p.amount;
        else unallocated -= p.amount;
        if (p.target == Pool.Rewards) remainingRewards += p.amount;
        else if (p.target == Pool.Funding) remainingFunding += p.amount;
        else unallocated += p.amount;
        emit Reallocated(id, p.source, p.target, p.amount);
    }

    function proposeRound(uint256 units, uint256 unitPrice, uint256 end)
        external
        onlyOwner
        returns (uint256 id)
    {
        uint48 height = SafeCast.toUint48(block.number - 1);
        uint256 voteEnd = block.timestamp + 1 days;
        if (
            units == 0 || units > remainingFunding || unitPrice == 0 || end <= voteEnd + 1 days
                || outstandingAt(height) == 0 || (block.timestamp < closes && roundLeft != 0)
        ) revert InvalidInput();

        id = ++changeCount;
        changes[id].height = height;
        changes[id].closes = voteEnd;
        roundTerms[id] = RoundTerms(round + 1, units, unitPrice, end);
        emit RoundProposed(id, round + 1, units, unitPrice, end, height, voteEnd);
    }

    function _openRound(RoundTerms storage terms) private {
        if (
            terms.number != round + 1 || block.timestamp >= terms.end
                || terms.units > remainingFunding || (block.timestamp < closes && roundLeft != 0)
        ) revert InvalidInput();
        round = terms.number;
        roundLeft = terms.units;
        price = terms.unitPrice;
        closes = terms.end;
        emit Offered(round, roundLeft, price, closes);
    }

    function subscribe(uint256 revision, uint256 units, uint256 maxCost, uint256 deadline)
        external
        nonReentrant
    {
        if (
            revision != round || block.timestamp >= closes || block.timestamp >= deadline
                || units == 0 || units > roundLeft
        ) revert InvalidInput();

        // Price is quoted per whole share; round fractional payments up to the smallest unit.
        uint256 due = Math.mulDiv(units, price, 1e6, Math.Rounding.Ceil);
        if (due > maxCost) revert InvalidInput();

        roundLeft -= units;
        remainingFunding -= units;
        uint256 beforeBalance = settlementToken.balanceOf(address(treasury));
        settlementToken.safeTransferFrom(msg.sender, address(treasury), due);
        if (settlementToken.balanceOf(address(treasury)) != beforeBalance + due) {
            revert InvalidInput();
        }

        _issue(msg.sender, units);
        emit Subscribed(revision, msg.sender, units, due);
    }
}
