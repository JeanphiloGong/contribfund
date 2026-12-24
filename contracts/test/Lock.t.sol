// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";
import {LifecycleTest} from "./Lifecycle.t.sol";
import {Corporate} from "../src/templates/corporate/Corporate.sol";
import {ContribRewardShare} from "../src/sdk/ContribRewardShare.sol";
import {IContributionReward} from "../src/sdk/IContributionReward.sol";

contract LockTest is LifecycleTest {
    function testLock() public {
        s.configure(Corporate.Plan(1000e6, address(this), 300e6, 400e6, 200e6, 100e6));
        s.issueFounders();
        IContributionReward rewards = s;

        vm.expectEmit(address(s));
        emit IContributionReward.RewardReserved("a", alice, 50e6);
        rewards.reserveReward("a", alice, 50e6);
        (address to, uint256 units, IContributionReward.RewardState state) =
            rewards.reservations("a");
        assertEq(to, alice);
        assertEq(units, 50e6);
        assertEq(uint8(state), uint8(IContributionReward.RewardState.Locked));
        assertEq(s.balanceOf(alice), 0);
        assertEq(s.totalSupply(), 300e6);
        assertEq(s.remainingRewards() - rewards.lockedRewards(), 350e6);

        vm.expectRevert(ContribRewardShare.InvalidReward.selector);
        rewards.reserveReward("a", bob, 1);
        vm.expectRevert(ContribRewardShare.InsufficientAllocation.selector);
        rewards.reserveReward("b", bob, 360e6);
        assertEq(rewards.lockedRewards(), 50e6);
        assertEq(s.unallocated(), 100e6);
        assertEq(s.remainingFunding(), 200e6);

        vm.expectEmit(address(s));
        emit IContributionReward.RewardCancelled("a");
        rewards.cancelReward("a");
        (,, state) = rewards.reservations("a");
        assertEq(uint8(state), uint8(IContributionReward.RewardState.Cancelled));
        assertEq(rewards.lockedRewards(), 0);
        assertEq(s.remainingRewards(), 400e6);
        vm.expectRevert(ContribRewardShare.InvalidReward.selector);
        rewards.reserveReward("a", bob, 1);
        vm.expectRevert(ContribRewardShare.InvalidReward.selector);
        rewards.cancelReward("a");

        rewards.reserveReward("b", bob, 360e6);
        rewards.reserveReward("c", alice, 40e6);
        rewards.cancelReward("b");
        assertEq(rewards.lockedRewards(), 40e6);
    }

    function testOnlyOwnerCanReserveAndCancel() public {
        s.configure(Corporate.Plan(1000e6, address(this), 300e6, 400e6, 200e6, 100e6));
        s.issueFounders();
        bytes memory unauthorized =
            abi.encodeWithSelector(Ownable.OwnableUnauthorizedAccount.selector, bob);
        vm.prank(bob);
        vm.expectRevert(unauthorized);
        s.reserveReward("a", alice, 50e6);
        s.reserveReward("a", alice, 50e6);
        vm.prank(bob);
        vm.expectRevert(unauthorized);
        s.cancelReward("a");
        assertEq(s.lockedRewards(), 50e6);
    }

    function testInvalidReservationsLeavePoolAvailable() public {
        s.configure(Corporate.Plan(1000e6, address(this), 300e6, 400e6, 200e6, 100e6));
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.reserveReward("a", alice, 1);
        s.issueFounders();
        vm.expectRevert(ContribRewardShare.InvalidReward.selector);
        s.reserveReward(0, alice, 1);
        vm.expectRevert(ContribRewardShare.InvalidReward.selector);
        s.reserveReward("a", alice, 0);
        vm.expectRevert(ContribRewardShare.InvalidReward.selector);
        s.reserveReward("a", address(0), 1);
        vm.expectRevert(ContribRewardShare.InvalidReward.selector);
        s.reserveReward("a", address(s), 1);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.reserveReward("a", address(t), 1);
        assertEq(s.lockedRewards(), 0);
        s.reserveReward("a", alice, 400e6);
        vm.expectRevert(ContribRewardShare.InsufficientAllocation.selector);
        s.reserveReward("b", bob, 1);
    }
}
