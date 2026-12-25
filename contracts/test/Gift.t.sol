// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {LifecycleTest} from "./Lifecycle.t.sol";
import {Corporate} from "../src/templates/corporate/Corporate.sol";
import {ContribRewardShare} from "../src/sdk/ContribRewardShare.sol";

contract GiftTest is LifecycleTest {
    function testTransfer() public {
        s.configure(Corporate.Plan(1000e6, address(this), 300e6, 400e6, 200e6, 100e6));
        s.issueFounders();
        s.setRewardExecutor(address(0xE1));
        s.reserveReward("pr", alice, 50e6);
        vm.prank(address(0xE1));
        s.releaseReward("pr", "merge");

        vm.startPrank(alice);
        s.transfer(bob, 10e6);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.transfer(address(t), 1);
        vm.stopPrank();

        assertEq(s.balanceOf(alice), 40e6);
        assertEq(s.balanceOf(bob), 10e6);
        assertEq(s.balanceOf(address(t)), 0);
        assertEq(u.balanceOf(address(t)), 0);
        assertEq(s.totalSupply(), 350e6);
        assertEq(s.cumulativeIssued(), 350e6);
        assertEq(s.remainingRewards(), 350e6);

        (address recipient, uint256 amount,) = s.reservations("pr");
        assertEq(recipient, alice);
        assertEq(amount, 50e6);
        assertTrue(s.contributionIssued("merge"));
        s.reserveReward("other", bob, 10e6);
        vm.expectRevert(ContribRewardShare.InvalidReward.selector);
        vm.prank(address(0xE1));
        s.releaseReward("other", "merge");
    }
}
