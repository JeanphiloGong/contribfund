// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {LifecycleTest} from "./Lifecycle.t.sol";
import {ShortAsset} from "./ShortPay.t.sol";
import {Corporate} from "../src/templates/corporate/Corporate.sol";
import {CorporateTreasury} from "../src/templates/corporate/CorporateTreasury.sol";

contract BuybackTest is LifecycleTest {
    function testOnlyAuthorizedSellerSettlesOnce() public {
        s.transfer(alice, 50e6);
        u.mint(address(t), 100e6);
        t.approveBuyback("bid", alice, 10e6, 20e6, block.timestamp + 60);
        vm.prank(alice);
        vm.expectRevert();
        t.acceptBuyback("bid");
        vm.prank(alice);
        s.approve(address(t), 10e6);
        vm.prank(bob);
        vm.expectRevert();
        t.acceptBuyback("bid");
        assertEq(t.committed(), 20e6);
        assertEq(s.balanceOf(address(t)), 0);

        vm.expectEmit(address(t));
        emit CorporateTreasury.Repurchased("bid", alice, 10e6, 20e6);
        vm.prank(alice);
        t.acceptBuyback("bid");
        assertEq(s.balanceOf(alice), 40e6);
        assertEq(s.balanceOf(address(t)), 10e6);
        assertEq(u.balanceOf(alice), 20e6);
        assertEq(t.committed(), 0);
        assertEq(t.available(), 80e6);
        vm.prank(alice);
        vm.expectRevert();
        t.acceptBuyback("bid");
        vm.warp(block.timestamp + 60);
        vm.expectRevert();
        t.expireBuyback("bid");
    }

    function testDeadlineBelongsToExpiry() public {
        u.mint(address(t), 20e6);
        t.approveBuyback("bid", address(this), 10e6, 20e6, block.timestamp + 60);
        s.approve(address(t), 10e6);
        vm.warp(block.timestamp + 60);
        vm.expectRevert();
        t.acceptBuyback("bid");
        t.expireBuyback("bid");
        assertEq(t.available(), 20e6);
        assertEq(s.balanceOf(address(t)), 0);
    }

    function testShortPaymentRollsBackStockCashAllowanceAndBid() public {
        u = new ShortAsset();
        s = new Corporate(
            "Test",
            "T",
            address(u),
            address(this),
            Corporate.Plan(1000e6, 300e6, 400e6, 200e6, 100e6),
            ""
        );
        t = s.treasury();
        u.mint(address(t), 20e6);
        t.approveBuyback("bid", address(this), 10e6, 20e6, block.timestamp + 60);
        s.approve(address(t), 10e6);
        vm.expectRevert();
        t.acceptBuyback("bid");
        (,,,, bool closed) = t.bids("bid");
        assertFalse(closed);
        assertEq(t.committed(), 20e6);
        assertEq(u.balanceOf(address(t)), 20e6);
        assertEq(u.balanceOf(address(this)), 0);
        assertEq(s.allowance(address(this), address(t)), 10e6);
        assertEq(s.balanceOf(address(t)), 0);
        assertEq(s.balanceOf(address(this)), 300e6);
    }
}
