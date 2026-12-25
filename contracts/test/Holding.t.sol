// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {LifecycleTest} from "./Lifecycle.t.sol";
import {Corporate} from "../src/templates/corporate/Corporate.sol";
import {ContribRewardShare} from "../src/sdk/ContribRewardShare.sol";

contract HoldingTest is LifecycleTest {
    address internal constant executor = address(0xE1);

    function buyBack() internal {
        s.setRewardExecutor(executor);
        s.reserveReward("pr", alice, 50e6);
        vm.prank(executor);
        s.releaseReward("pr", "merge");
        vm.roll(block.number + 1);
        u.mint(address(t), 100e6);
        t.approveBuyback("bid", alice, 10e6, 20e6, block.timestamp + 60);
        vm.startPrank(alice);
        s.approve(address(t), 10e6);
        t.acceptBuyback("bid");
        vm.stopPrank();
        vm.roll(block.number + 1);
    }

    function proposeStock(uint256 amount) internal returns (uint256) {
        return s.proposeChange(Corporate.Pool.TreasuryStock, Corporate.Pool.Rewards, amount, "PRs");
    }

    function testHoldingAndHistoricalVotingPower() public {
        buyBack();
        uint48 height = uint48(block.number - 1);
        assertEq(s.totalSupply(), 350e6);
        assertEq(s.outstanding(), 340e6);
        assertEq(s.outstandingAt(height - 1), 350e6);
        assertEq(s.outstandingAt(height), 340e6);
        assertEq(s.eligibleAt(alice, height - 1), 50e6);
        assertEq(s.eligibleAt(alice, height), 40e6);
        assertEq(s.eligibleAt(address(t), height), 0);
        assertEq(s.remainingRewards(), 350e6);
        assertEq(s.rewardStock(), 0);
        vm.prank(alice);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.transfer(address(t), 1);
        vm.expectRevert(ContribRewardShare.InsufficientAllocation.selector);
        s.reserveReward("next", bob, 350e6 + 1);
        uint256 id = proposeStock(10e6);
        vm.prank(address(t));
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.voteChange(id, true);
        vm.prank(alice);
        s.voteChange(id, true);
        vm.warp(block.timestamp + 2 days);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.executeChange(id);
        assertEq(s.rewardStock(), 0);
    }

    function testStockCannotBecomeIssuanceQuotaOrBeAllocatedTwice() public {
        buyBack();
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.proposeChange(Corporate.Pool.TreasuryStock, Corporate.Pool.Funding, 1, "sell");
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.proposeChange(Corporate.Pool.TreasuryStock, Corporate.Pool.Unallocated, 1, "restore");
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.proposeChange(Corporate.Pool.Rewards, Corporate.Pool.TreasuryStock, 1, "stock");
        uint256 id = proposeStock(6e6);
        uint256 rival = proposeStock(5e6);
        s.voteChange(id, true);
        s.voteChange(rival, true);
        vm.warp(block.timestamp + 1 days);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.executeChange(id);
        vm.warp(block.timestamp + 1 days);
        s.executeChange(id);
        vm.expectRevert(ContribRewardShare.InsufficientAllocation.selector);
        s.executeChange(rival);
        assertEq(s.availableQuota(Corporate.Pool.TreasuryStock), 4e6);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.retire(4e6 + 1);
        s.retire(4e6);
        assertEq(s.balanceOf(address(t)), 6e6);
        assertEq(s.rewardStock(), 6e6);
        assertEq(s.availableQuota(Corporate.Pool.Rewards), 350e6);
    }

    function testStockFundsContributionAfterIssuancePoolIsExhausted() public {
        buyBack();
        uint256 id = proposeStock(10e6);
        s.voteChange(id, true);
        s.reserveReward("last", alice, 350e6);
        vm.prank(executor);
        s.releaseReward("last", "last-merge");
        assertEq(s.remainingRewards(), 0);
        vm.warp(block.timestamp + 2 days);
        s.executeChange(id);
        s.reserveReward("new", bob, 10e6);
        assertEq(s.availableQuota(Corporate.Pool.Rewards), 0);
        vm.prank(executor);
        vm.expectRevert(ContribRewardShare.InvalidReward.selector);
        s.releaseReward("new", "merge");
        assertEq(s.rewardStock(), 10e6);
        vm.prank(executor);
        s.releaseReward("new", "new-merge");
        assertEq(s.rewardStock(), 0);
        assertEq(s.balanceOf(address(t)), 0);
        assertEq(s.balanceOf(bob), 10e6);
        assertEq(s.outstanding(), 700e6);
        assertEq(s.totalSupply(), 700e6);
        assertEq(s.cumulativeIssued(), 700e6);
        assertEq(s.remainingRewards(), 0);
        vm.roll(block.number + 1);
        assertEq(s.eligibleAt(bob, uint48(block.number - 1)), 10e6);
    }

    function testMixedRewardProtectsLocksAndOnlyIssuesTheDifference() public {
        buyBack();
        uint256 id = proposeStock(10e6);
        s.voteChange(id, true);
        vm.warp(block.timestamp + 2 days);
        s.executeChange(id);
        s.reserveReward("cancel", alice, 360e6);
        vm.expectRevert(ContribRewardShare.InsufficientAllocation.selector);
        s.reserveReward("extra", alice, 1);
        s.cancelReward("cancel");
        s.reserveReward("new", bob, 15e6);
        assertEq(s.availableQuota(Corporate.Pool.Rewards), 345e6);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.proposeChange(Corporate.Pool.Rewards, Corporate.Pool.Funding, 345e6 + 1, "round");
        vm.prank(executor);
        s.releaseReward("new", "new-merge");
        assertEq(s.balanceOf(bob), 15e6);
        assertEq(s.balanceOf(address(t)), 0);
        assertEq(s.rewardStock(), 0);
        assertEq(s.lockedRewards(), 0);
        assertEq(s.remainingRewards(), 345e6);
        assertEq(s.cumulativeIssued(), 355e6);
        assertEq(s.totalSupply(), 355e6);
        assertEq(s.outstanding(), 355e6);
    }
}
