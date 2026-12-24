// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {ContribShare} from "../../sdk/ContribShare.sol";
import {ContribRewardShare} from "../../sdk/ContribRewardShare.sol";
import {CorporateTreasury} from "./CorporateTreasury.sol";

contract Corporate is ContribRewardShare {
    error InvalidInput();
    CorporateTreasury public immutable treasury;
    IERC20 public immutable settlementToken;

    constructor(string memory name_, string memory symbol_, address asset, address admin)
        ContribShare(name_, symbol_, 6, admin)
    {
        if (asset.code.length == 0) revert InvalidInput();
        settlementToken = IERC20(asset);
        treasury = new CorporateTreasury(settlementToken, admin);
    }

    struct Plan {
        uint256 cap;
        address founder;
        uint256 initial;
        uint256 incentive;
        uint256 funding;
        uint256 unallocated;
    }

    uint256 public maxSupply;
    uint256 public cumulativeIssued;
    address public founder;
    bool public initialized;
    uint256 public remainingFounder;
    uint256 public remainingRewards;
    uint256 public remainingFunding;
    uint256 public unallocated;

    event Configured(address indexed founder, uint256 cap);

    function validatePlan(Plan calldata p) public view {
        if (p.founder == address(0) || p.founder == address(this) || p.founder == address(treasury))
        {
            revert InvalidInput();
        }
        if (
            p.cap > type(uint208).max || p.initial == 0 || p.incentive == 0
                || p.initial + p.incentive + p.funding + p.unallocated != p.cap
        ) {
            revert InvalidInput();
        }
    }

    function configure(Plan calldata p) external onlyOwner {
        if (maxSupply != 0) revert InvalidInput();
        validatePlan(p);

        maxSupply = p.cap;
        founder = p.founder;
        remainingFounder = p.initial;
        remainingRewards = p.incentive;
        remainingFunding = p.funding;
        unallocated = p.unallocated;
        emit Configured(p.founder, p.cap);
    }

    function issueFounders() external onlyOwner {
        uint256 amount = remainingFounder;
        if (initialized || amount == 0) revert InvalidInput();

        remainingFounder = 0;
        initialized = true;
        _issue(founder, amount);
    }

    function _issue(address to, uint256 amount) private {
        if (amount == 0 || cumulativeIssued + amount > maxSupply) revert InvalidInput();
        cumulativeIssued += amount;
        _mint(to, amount);
    }

    function _update(address from, address to, uint256 amount) internal override {
        if (to == address(this) || (to == address(treasury) && msg.sender != address(treasury))) {
            revert InvalidInput();
        }
        super._update(from, to, amount);
    }

    function _rewardCapacity(address recipient) internal view override returns (uint256) {
        if (!initialized || recipient == address(treasury)) revert InvalidInput();
        return remainingRewards;
    }

    function _deliverReward(address recipient, uint256 amount) internal override {
        remainingRewards -= amount;
        _issue(recipient, amount);
    }
}
