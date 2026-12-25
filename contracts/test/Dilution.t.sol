// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {LifecycleTest} from "./Lifecycle.t.sol";

contract DilutionTest is LifecycleTest {
    function testSubscriptionDilutesExistingSharesButTransferDoesNot() public {
        address executor = address(0xE1);
        s.setRewardExecutor(executor);
        s.reserveReward("pr", alice, 50e6);
        vm.prank(executor);
        s.releaseReward("pr", "merge");
        uint48 afterReward = uint48(block.number);

        vm.roll(block.number + 1);
        uint256 id = s.proposeRound(100e6, 2e6, block.timestamp + 7 days);
        s.voteChange(id, true);
        vm.warp(block.timestamp + 2 days);
        s.executeChange(id);
        assertEq(s.outstanding(), 350e6);

        vm.roll(block.number + 1);
        u.mint(bob, 100e6);
        vm.startPrank(bob);
        u.approve(address(s), 100e6);
        s.subscribe(1, 50e6, 100e6, block.timestamp + 60);
        vm.stopPrank();
        uint48 afterSubscription = uint48(block.number);

        vm.roll(block.number + 1);
        vm.prank(alice);
        assertTrue(s.transfer(bob, 10e6));
        assertEq(s.balanceOf(alice), 40e6);
        assertEq(s.balanceOf(bob), 60e6);
        assertEq(s.outstanding(), 400e6);

        // Read both historical snapshots after the transfer.
        assertEq(s.eligibleAt(alice, afterReward), 50e6);
        assertEq(s.outstandingAt(afterReward), 350e6);
        assertEq(s.eligibleAt(alice, afterSubscription), 50e6);
        assertEq(s.eligibleAt(bob, afterSubscription), 50e6);
        assertEq(s.outstandingAt(afterSubscription), 400e6);
        assertEq(s.maxSupply(), 1000e6);
    }
}
