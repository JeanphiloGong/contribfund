// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {LifecycleTest} from "./Lifecycle.t.sol";
import {Corporate} from "../src/templates/corporate/Corporate.sol";
import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";

contract RetireTest is LifecycleTest {
    function testRetireOnlyStockWithoutRestoringQuota() public {
        s.setRewardExecutor(address(0xE1));
        s.reserveReward("pr", alice, 50e6);
        vm.prank(address(0xE1));
        s.releaseReward("pr", "merge");
        u.mint(address(t), 20e6);
        t.approveBuyback("bid", alice, 10e6, 20e6, block.timestamp + 60);
        vm.startPrank(alice);
        s.approve(address(t), 10e6);
        t.acceptBuyback("bid");
        vm.expectRevert(abi.encodeWithSelector(Ownable.OwnableUnauthorizedAccount.selector, alice));
        s.retire(10e6);
        vm.stopPrank();
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.retire(0);
        vm.roll(block.number + 1);
        vm.expectEmit(address(s));
        emit Corporate.Retired(10e6);
        s.retire(10e6);
        vm.roll(block.number + 1);
        assertEq(s.balanceOf(address(t)), 0);
        assertEq(s.balanceOf(alice), 40e6);
        assertEq(s.outstandingAt(uint48(block.number - 2)), 340e6);
        assertEq(s.outstandingAt(uint48(block.number - 1)), 340e6);
        assertEq(s.totalSupply(), 340e6);
        assertEq(s.cumulativeIssued(), 350e6);
        assertEq(s.remainingFunding(), 200e6);
        assertEq(s.remainingRewards(), 350e6);
        assertEq(s.unallocated(), 100e6);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.retire(1);
    }
}
