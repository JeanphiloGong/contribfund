// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {LifecycleTest} from "./Lifecycle.t.sol";
import {Corporate} from "../src/templates/corporate/Corporate.sol";
import {Cooperative} from "../src/templates/cooperative/Cooperative.sol";
import {DAO} from "../src/templates/dao/DAO.sol";
import {ContribRewardShare} from "../src/sdk/ContribRewardShare.sol";
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";

contract TemplatesTest is LifecycleTest {
    function exercise(ContribRewardShare token, uint256 capacity, address source) internal {
        address executor = address(0xE1);
        token.setRewardExecutor(executor);
        uint256 initial = token.totalSupply();
        uint256 held = token.balanceOf(address(token));
        assertEq(token.decimals(), 6);
        vm.prank(bob);
        vm.expectRevert();
        token.reserveReward("a", alice, 50e6);
        token.reserveReward("a", alice, 50e6);
        vm.expectRevert(ContribRewardShare.InsufficientAllocation.selector);
        token.reserveReward("b", bob, capacity - 50e6 + 1);
        token.cancelReward("a");
        vm.expectRevert(ContribRewardShare.InvalidReward.selector);
        token.reserveReward("a", alice, 50e6);
        token.reserveReward("b", alice, 50e6);
        (address recipient, uint256 amount,) = token.reservations("b");
        assertEq(recipient, alice);
        assertEq(amount, 50e6);
        vm.expectRevert(ContribRewardShare.UnauthorizedExecutor.selector);
        token.releaseReward("b", "merge");
        vm.expectEmit(address(token));
        emit IERC20.Transfer(source, alice, 50e6);
        vm.startPrank(executor);
        token.releaseReward("b", "merge");
        vm.expectRevert(ContribRewardShare.InvalidReward.selector);
        token.releaseReward("b", "other");
        vm.stopPrank();
        token.reserveReward("c", bob, 1e6);
        vm.expectRevert(ContribRewardShare.InvalidReward.selector);
        vm.prank(executor);
        token.releaseReward("c", "merge");
        assertEq(token.lockedRewards(), 1e6);
        assertEq(token.balanceOf(alice), 50e6);
        if (source == address(0)) {
            assertEq(token.totalSupply(), initial + 50e6);
        } else {
            assertEq(token.totalSupply(), initial);
            assertEq(token.balanceOf(source), held - 50e6);
        }
        vm.startPrank(alice);
        vm.expectRevert();
        token.transfer(address(token), 1);
        token.approve(address(this), 10e6);
        vm.stopPrank();
        token.transferFrom(alice, bob, 10e6);
        assertEq(token.balanceOf(bob), 10e6);
        assertEq(token.balanceOf(alice), 40e6);
    }

    function testSameWorkflow() public {
        s.configure(Corporate.Plan(1000e6, address(this), 300e6, 400e6, 200e6, 100e6));
        s.issueFounders();
        Cooperative coop = new Cooperative(address(this), u);
        DAO dao = new DAO(address(this), u);
        exercise(s, 400e6, address(0));
        exercise(coop, 5_000_000e6, address(coop));
        exercise(dao, 3_000_000e6, address(dao));
        assertEq(s.totalSupply(), 350e6);
        assertEq(coop.remainingRewards(), 4_999_950e6);
        assertEq(dao.remainingRewards(), 2_999_950e6);
        assertEq(coop.totalSupply(), 10_000_000e6);
        assertEq(dao.totalSupply(), 10_000_000e6);
    }
}
