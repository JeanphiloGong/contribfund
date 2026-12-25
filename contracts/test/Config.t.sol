// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {LifecycleTest} from "./Lifecycle.t.sol";
import {Corporate} from "../src/templates/corporate/Corporate.sol";
import {ContribRewardShare} from "../src/sdk/ContribRewardShare.sol";

contract ConfigTest is LifecycleTest {
    function propose() internal returns (uint256) {
        vm.roll(block.number + 1);
        return s.proposeChange(Corporate.Pool.Unallocated, Corporate.Pool.Rewards, 60e6, "more PRs");
    }

    function testSingleHolderStillWaitsAndCannotExecuteTwice() public {
        uint256 id = propose();
        s.voteChange(id, true);
        vm.warp(block.timestamp + 1 days);
        vm.expectRevert();
        s.executeChange(id);
        vm.warp(block.timestamp + 1 days);
        vm.prank(bob);
        s.executeChange(id);
        assertEq(s.remainingRewards(), 460e6);
        assertEq(s.unallocated(), 40e6);
        assertEq(s.totalSupply(), 300e6);
        vm.expectRevert();
        s.executeChange(id);
    }

    function testSixtyPercentCannotPass() public {
        assertTrue(s.transfer(alice, 120e6));
        uint256 id = propose();
        s.voteChange(id, true);
        vm.warp(block.timestamp + 2 days);
        vm.expectRevert();
        s.executeChange(id);
    }

    function testExactlyTwoThirdsAndNoDoubleCountingAfterTransfer() public {
        assertTrue(s.transfer(alice, 100e6));
        uint256 id = propose();
        assertTrue(s.transfer(bob, 200e6));
        vm.prank(bob);
        vm.expectRevert();
        s.voteChange(id, true);
        s.voteChange(id, true);
        vm.expectRevert();
        s.voteChange(id, true);
        vm.warp(block.timestamp + 2 days);
        s.executeChange(id);
        assertEq(s.remainingRewards(), 460e6);
    }

    function testExecutionProtectsLaterLocksAndCompetingProposals() public {
        uint256 id = propose();
        uint256 rival = propose();
        uint256 funding =
            s.proposeChange(Corporate.Pool.Rewards, Corporate.Pool.Funding, 80e6, "round");
        s.voteChange(id, true);
        s.voteChange(rival, true);
        s.voteChange(funding, true);
        s.reserveReward("open", alice, 390e6);
        vm.warp(block.timestamp + 2 days);
        s.executeChange(id);
        vm.expectRevert(ContribRewardShare.InsufficientAllocation.selector);
        s.executeChange(rival);
        vm.expectRevert(ContribRewardShare.InsufficientAllocation.selector);
        s.executeChange(funding);
        assertEq(s.lockedRewards(), 390e6);
        assertEq(s.remainingFunding(), 200e6);
    }

    function testOnlyOwnerProposesAndOnlySnapshotHoldersVote() public {
        vm.roll(block.number + 1);
        vm.prank(alice);
        vm.expectRevert();
        s.proposeChange(Corporate.Pool.Funding, Corporate.Pool.Unallocated, 10e6, "release");
        uint256 id =
            s.proposeChange(Corporate.Pool.Funding, Corporate.Pool.Unallocated, 10e6, "release");
        vm.prank(alice);
        vm.expectRevert();
        s.voteChange(id, true);
        s.voteChange(id, true);
        vm.warp(block.timestamp + 2 days);
        s.executeChange(id);
        assertEq(s.remainingFunding(), 190e6);
        assertEq(s.unallocated(), 110e6);
        assertEq(s.cumulativeIssued(), 300e6);
    }

    function testRejectInvalidChanges() public {
        vm.roll(block.number + 1);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.proposeChange(Corporate.Pool.Rewards, Corporate.Pool.Rewards, 1, "same pool");
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.proposeChange(Corporate.Pool.Funding, Corporate.Pool.Rewards, 201e6, "more");
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.proposeChange(Corporate.Pool.Funding, Corporate.Pool.Rewards, 0, "zero");
    }
}
