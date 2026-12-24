// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {LifecycleTest} from "./Lifecycle.t.sol";
import {Corporate} from "../src/templates/corporate/Corporate.sol";
import {Exchange} from "../src/market/Exchange.sol";

contract TradeTest is LifecycleTest {
    function testTrade() public {
        s.configure(Corporate.Plan(1000e6, address(this), 300e6, 400e6, 200e6, 100e6));
        s.issueFounders();
        s.reserveReward("pr", alice, 50e6);
        s.releaseReward("pr", "merge");
        assertEq(s.balanceOf(alice), 50e6);
        assertEq(s.totalSupply(), 350e6);

        Exchange exchange = new Exchange(s, u);
        u.mint(bob, 30e6);
        vm.startPrank(alice);
        s.approve(address(exchange), 10e6);
        uint256 id = exchange.list(bob, 10e6, 30e6, block.timestamp + 60);
        vm.stopPrank();

        vm.startPrank(bob);
        u.approve(address(exchange), 30e6);
        exchange.settle(id);
        vm.expectRevert(Exchange.InvalidOrder.selector);
        exchange.settle(id);
        vm.stopPrank();

        assertEq(s.balanceOf(alice), 40e6);
        assertEq(s.balanceOf(bob), 10e6);
        assertEq(u.balanceOf(alice), 30e6);
        assertEq(u.balanceOf(bob), 0);
        assertEq(s.totalSupply(), 350e6);
        assertEq(u.balanceOf(address(t)), 0);
    }
}
