// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {LifecycleTest} from "./Lifecycle.t.sol";
import {Corporate} from "../src/templates/corporate/Corporate.sol";
import {ContribRewardShare} from "../src/sdk/ContribRewardShare.sol";
import {IContributionReward} from "../src/sdk/IContributionReward.sol";

contract RewardTest is LifecycleTest {
    function testReservationKeepsSharesUnissuedUntilRelease() public {
        bytes32 decision = "decision-17";
        bytes32 key = keccak256("repo7-merge17");
        s.configure(Corporate.Plan(1000e6, address(this), 300e6, 400e6, 200e6, 100e6));
        s.issueFounders();

        IContributionReward rewards = s;
        rewards.reserveReward(decision, alice, 50e6);

        assertEq(s.balanceOf(alice), 0);
        assertEq(s.totalSupply(), 300e6);
        assertEq(s.remainingRewards(), 400e6);
        assertEq(rewards.lockedRewards(), 50e6);
        assertFalse(rewards.contributionIssued(key));

        rewards.releaseReward(decision, key);

        assertEq(s.balanceOf(alice), 50e6);
        assertEq(s.totalSupply(), 350e6);
        assertEq(s.remainingRewards(), 350e6);
        assertEq(rewards.lockedRewards(), 0);
        assertTrue(rewards.contributionIssued(key));
    }

    function testAward() public {
        bytes32 decision = "decision-17";
        bytes32 key = keccak256("repo7-merge17");
        s.configure(Corporate.Plan(1000e6, address(this), 300e6, 400e6, 200e6, 100e6));
        s.issueFounders();
        IContributionReward rewards = s;
        rewards.reserveReward(decision, alice, 50e6);

        vm.prank(bob);
        vm.expectRevert(abi.encodeWithSelector(Ownable.OwnableUnauthorizedAccount.selector, bob));
        rewards.releaseReward(decision, key);
        vm.expectRevert(ContribRewardShare.InvalidReward.selector);
        rewards.releaseReward(decision, 0);
        assertEq(rewards.lockedRewards(), 50e6);
        assertFalse(rewards.contributionIssued(key));

        vm.expectEmit(address(s));
        emit IERC20.Transfer(address(0), alice, 50e6);
        vm.expectEmit(address(s));
        emit IContributionReward.Awarded(decision, key, alice, 50e6);
        rewards.releaseReward(decision, key);

        (,, IContributionReward.RewardState state) = rewards.reservations(decision);
        assertEq(uint8(state), uint8(IContributionReward.RewardState.Released));
        assertTrue(rewards.contributionIssued(key));
        assertEq(s.balanceOf(alice), 50e6);
        assertEq(s.remainingRewards(), 350e6);
        assertEq(s.cumulativeIssued(), 350e6);
        assertEq(s.totalSupply(), 350e6);
        assertEq(rewards.lockedRewards(), 0);
        assertEq(u.balanceOf(address(t)), 0);

        vm.expectRevert(ContribRewardShare.InvalidReward.selector);
        rewards.releaseReward(decision, "different-merge");
        vm.expectRevert(ContribRewardShare.InvalidReward.selector);
        rewards.cancelReward(decision);
        assertFalse(rewards.contributionIssued("different-merge"));

        bytes32 other = "decision-18";
        rewards.reserveReward(other, bob, 10e6);
        vm.expectRevert(ContribRewardShare.InvalidReward.selector);
        rewards.releaseReward(other, key);
        assertEq(rewards.lockedRewards(), 10e6);
        assertEq(s.balanceOf(bob), 0);
        rewards.releaseReward(other, "different-merge");
        assertEq(s.balanceOf(bob), 10e6);
        assertEq(rewards.lockedRewards(), 0);
    }

    function testUnknownOrCancelledDecisionCannotIssue() public {
        s.configure(Corporate.Plan(1000e6, address(this), 300e6, 400e6, 200e6, 100e6));
        s.issueFounders();
        vm.expectRevert(ContribRewardShare.InvalidReward.selector);
        s.releaseReward("unknown", "merge");
        s.reserveReward("a", alice, 50e6);
        s.cancelReward("a");
        vm.expectRevert(ContribRewardShare.InvalidReward.selector);
        s.releaseReward("a", "merge");
        assertFalse(s.contributionIssued("merge"));
        assertEq(s.balanceOf(alice), 0);
        assertEq(s.remainingRewards(), 400e6);
    }
}
