// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";
import {ContribRewardShare} from "../src/sdk/ContribRewardShare.sol";
import {LifecycleTest} from "./Lifecycle.t.sol";
import {Corporate} from "../src/templates/corporate/Corporate.sol";

contract RoundTest is LifecycleTest {
    function testRejectsInvalidRoundProposals() public {
        vm.roll(block.number + 1);
        uint256 end = block.timestamp + 7 days;
        vm.prank(alice);
        vm.expectRevert(abi.encodeWithSelector(Ownable.OwnableUnauthorizedAccount.selector, alice));
        s.proposeRound(100e6, 2e6, end);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.proposeRound(0, 2e6, end);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.proposeRound(201e6, 2e6, end);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.proposeRound(100e6, 0, end);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.proposeRound(100e6, 2e6, block.timestamp + 2 days);
        assertEq(s.changeCount(), 0);
    }

    function testSoleHolderStillWaits() public {
        vm.roll(block.number + 1);
        uint256 end = block.timestamp + 7 days;
        vm.expectEmit(address(s));
        emit Corporate.RoundProposed(
            1, 1, 100e6, 2e6, end, uint48(block.number - 1), block.timestamp + 1 days
        );
        uint256 id = s.proposeRound(100e6, 2e6, end);
        s.voteChange(id, true);
        vm.warp(block.timestamp + 2 days - 1);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.executeChange(id);
        assertEq(s.round(), 0);
        assertEq(s.availableQuota(Corporate.Pool.Funding), 200e6);
        vm.warp(block.timestamp + 1);
        vm.expectEmit(address(s));
        emit Corporate.Offered(1, 100e6, 2e6, end);
        vm.prank(bob);
        s.executeChange(id);
        assertEq(s.round(), 1);
        assertEq(s.roundLeft(), 100e6);
        assertEq(s.price(), 2e6);
        assertEq(s.closes(), end);
        assertEq(s.availableQuota(Corporate.Pool.Funding), 100e6);
        assertEq(s.remainingFunding(), 200e6);
        assertEq(s.totalSupply(), 300e6);
        assertEq(t.available(), 0);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.executeChange(id);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.proposeRound(1, 1, end);
        vm.warp(end);
        assertEq(s.availableQuota(Corporate.Pool.Funding), 200e6);
    }

    function testSixtyPercentFails() public {
        assertTrue(s.transfer(alice, 120e6));
        vm.roll(block.number + 1);
        uint256 id = s.proposeRound(100e6, 2e6, block.timestamp + 7 days);
        s.voteChange(id, true);
        vm.warp(block.timestamp + 2 days);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.executeChange(id);
        assertEq(s.round(), 0);
    }

    function testTwoThirdsAndCompetingQuotes() public {
        assertTrue(s.transfer(alice, 100e6));
        vm.roll(block.number + 1);
        uint256 end = block.timestamp + 7 days;
        uint256 first = s.proposeRound(100e6, 2e6, end);
        uint256 other = s.proposeRound(80e6, 3e6, end + 7 days);
        s.voteChange(first, true);
        s.voteChange(other, true);
        vm.warp(block.timestamp + 2 days);
        s.executeChange(first);
        vm.warp(end);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.executeChange(other);
        assertEq(s.round(), 1);
        assertEq(s.price(), 2e6);

        uint256 next = s.proposeRound(80e6, 3e6, end + 7 days);
        s.voteChange(next, true);
        vm.warp(block.timestamp + 2 days);
        s.executeChange(next);
        assertEq(s.round(), 2);
        assertEq(s.price(), 3e6);
        assertEq(s.roundLeft(), 80e6);
    }

    function testOpenRoundProtectsFundingUntilExpiry() public {
        vm.roll(block.number + 1);
        uint256 end = block.timestamp + 7 days;
        uint256 move =
            s.proposeChange(Corporate.Pool.Funding, Corporate.Pool.Rewards, 150e6, "rewards");
        uint256 offer = s.proposeRound(100e6, 2e6, end);
        s.voteChange(move, true);
        s.voteChange(offer, true);
        vm.warp(block.timestamp + 2 days);
        s.executeChange(offer);
        vm.expectRevert(ContribRewardShare.InsufficientAllocation.selector);
        s.executeChange(move);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.proposeChange(Corporate.Pool.Funding, Corporate.Pool.Rewards, 101e6, "more");
        vm.warp(end);
        s.executeChange(move);
        assertEq(s.availableQuota(Corporate.Pool.Funding), 50e6);
        assertEq(s.remainingRewards(), 550e6);
    }

    function testRecheckQuotaAndExpiry() public {
        vm.roll(block.number + 1);
        uint256 end = block.timestamp + 7 days;
        uint256 offer = s.proposeRound(100e6, 2e6, end);
        uint256 late = s.proposeRound(1e6, 2e6, end);
        uint256 move =
            s.proposeChange(Corporate.Pool.Funding, Corporate.Pool.Rewards, 150e6, "rewards");
        s.voteChange(offer, true);
        s.voteChange(late, true);
        s.voteChange(move, true);
        vm.warp(block.timestamp + 2 days);
        s.executeChange(move);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.executeChange(offer);
        vm.warp(end);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.executeChange(late);
        assertEq(s.remainingFunding(), 50e6);
        assertEq(s.round(), 0);
    }
}
