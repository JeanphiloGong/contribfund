// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

interface IContributionReward {
    enum RewardState {
        None,
        Locked,
        Released,
        Cancelled
    }

    event RewardReserved(bytes32 indexed decision, address indexed recipient, uint256 amount);
    event RewardCancelled(bytes32 indexed decision);
    event Awarded(
        bytes32 indexed decision, bytes32 indexed key, address indexed recipient, uint256 amount
    );

    function reservations(bytes32 decision) external view returns (address, uint256, RewardState);
    function lockedRewards() external view returns (uint256);
    function reserveReward(bytes32 decision, address recipient, uint256 amount) external;
    function cancelReward(bytes32 decision) external;
    function releaseReward(bytes32 decision, bytes32 key) external;
    function contributionIssued(bytes32 key) external view returns (bool);
}
