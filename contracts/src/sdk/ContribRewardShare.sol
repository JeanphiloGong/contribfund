// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {ContribShare} from "./ContribShare.sol";
import {IContributionReward} from "./IContributionReward.sol";

abstract contract ContribRewardShare is ContribShare, IContributionReward {
    error InvalidReward();
    error InsufficientAllocation();
    error UnauthorizedExecutor();

    event RewardExecutorChanged(address indexed previous, address indexed next);

    struct Reward {
        address recipient;
        uint256 amount;
        RewardState state;
    }

    uint256 public override lockedRewards;
    mapping(bytes32 => Reward) public override reservations;
    mapping(bytes32 => bool) public override contributionIssued;

    address public rewardExecutor;

    function setRewardExecutor(address next) external onlyOwner {
        if (next == owner()) revert UnauthorizedExecutor();
        emit RewardExecutorChanged(rewardExecutor, next);
        rewardExecutor = next;
    }

    /// Total deliverable amount, including outstanding reservations.
    function _rewardCapacity(address recipient) internal view virtual returns (uint256);

    function _deliverReward(address recipient, uint256 amount) internal virtual;

    function reserveReward(bytes32 decision, address recipient, uint256 amount) external onlyOwner {
        if (
            decision == 0 || reservations[decision].state != RewardState.None
                || recipient == address(0) || recipient == address(this) || amount == 0
        ) revert InvalidReward();
        if (amount > _rewardCapacity(recipient) - lockedRewards) revert InsufficientAllocation();
        reservations[decision] =
            Reward({recipient: recipient, amount: amount, state: RewardState.Locked});
        lockedRewards += amount;
        emit RewardReserved(decision, recipient, amount);
    }

    function cancelReward(bytes32 decision) external onlyOwner {
        Reward storage reward = reservations[decision];
        if (reward.state != RewardState.Locked) revert InvalidReward();
        reward.state = RewardState.Cancelled;
        lockedRewards -= reward.amount;
        emit RewardCancelled(decision);
    }

    function releaseReward(bytes32 decision, bytes32 key) external {
        // The executor may have accepted ownership since it was appointed.
        if (msg.sender != rewardExecutor || msg.sender == owner()) revert UnauthorizedExecutor();
        Reward storage reward = reservations[decision];
        if (reward.state != RewardState.Locked || key == 0 || contributionIssued[key]) {
            revert InvalidReward();
        }
        reward.state = RewardState.Released;
        contributionIssued[key] = true;
        lockedRewards -= reward.amount;
        _deliverReward(reward.recipient, reward.amount);
        emit Awarded(decision, key, reward.recipient, reward.amount);
    }
}
