// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {LifecycleTest} from "./Lifecycle.t.sol";
import {SingleOwner} from "../src/templates/governance/SingleOwner.sol";
import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";

contract BudgetTest is LifecycleTest {
    function testExpiryReleasesOnlyTheExpiredBidAndUnblocksSpending() public {
        u.mint(address(t), 25e6);
        uint256 end = block.timestamp + 60;
        t.approveBuyback("bid", alice, 10e6, 20e6, end);
        assertEq(t.available(), 5e6);
        assertEq(u.balanceOf(address(t)), 25e6);
        SingleOwner policy = SingleOwner(address(t.spendingPolicy()));
        uint256 payment = policy.propose("invoice", bob, 6e6, "hosting");
        policy.approve(payment);
        vm.expectRevert();
        policy.execute(payment);
        assertFalse(t.paid("invoice"));
        assertTrue(policy.canExecute(payment));

        vm.expectRevert();
        t.expireBuyback("bid");
        vm.expectRevert();
        t.approveBuyback("other", bob, 3e6, 6e6, end + 60);
        t.approveBuyback("other", bob, 2e6, 4e6, end + 60);
        vm.warp(end);
        vm.prank(bob);
        t.expireBuyback("bid");
        assertEq(t.committed(), 4e6);
        assertEq(t.available(), 21e6);
        vm.expectRevert();
        t.expireBuyback("bid");
        vm.expectRevert();
        t.approveBuyback("bid", alice, 1, 1, end + 60);
        vm.warp(end + 60);
        t.expireBuyback("other");
        assertEq(t.available(), 25e6);
        policy.execute(payment);
        assertEq(u.balanceOf(bob), 6e6);
    }

    function testOnlyOwnerCanReserveCashForValidTermsOnce() public {
        u.mint(address(t), 25e6);
        uint256 end = block.timestamp + 60;
        vm.expectRevert(abi.encodeWithSelector(Ownable.OwnableUnauthorizedAccount.selector, alice));
        vm.prank(alice);
        t.approveBuyback("bid", alice, 1, 1, end);
        vm.expectRevert();
        t.approveBuyback(0, alice, 1, 1, end);
        vm.expectRevert();
        t.approveBuyback("bid", address(0), 1, 1, end);
        vm.expectRevert();
        t.approveBuyback("bid", alice, 0, 1, end);
        vm.expectRevert();
        t.approveBuyback("bid", alice, 1, 0, end);
        vm.expectRevert();
        t.approveBuyback("bid", alice, 1, 1, block.timestamp);
        t.approveBuyback("bid", alice, 1, 1, end);
        vm.expectRevert();
        t.approveBuyback("bid", bob, 2, 2, end);
        assertEq(t.committed(), 1);
    }
}
