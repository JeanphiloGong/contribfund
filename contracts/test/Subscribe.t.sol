// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {IERC20Errors} from "@openzeppelin/contracts/interfaces/draft-IERC6093.sol";
import {LifecycleTest} from "./Lifecycle.t.sol";
import {Corporate} from "../src/templates/corporate/Corporate.sol";

contract SubscribeTest is LifecycleTest {
    function openApprovedRound(uint256 unitPrice) internal {
        vm.roll(block.number + 1);
        uint256 id = s.proposeRound(100e6, unitPrice, block.timestamp + 2 days + 60);
        s.voteChange(id, true);
        vm.warp(block.timestamp + 2 days);
        s.executeChange(id);
    }

    function testSubscribe() public {
        openApprovedRound(2e6);
        u.mint(bob, 100e6);
        vm.startPrank(bob);
        u.approve(address(s), 100e6);
        assertEq(s.balanceOf(bob), 0);
        assertEq(t.available(), 0);
        vm.expectEmit(address(u));
        emit IERC20.Transfer(bob, address(t), 100e6);
        vm.expectEmit(address(s));
        emit IERC20.Transfer(address(0), bob, 50e6);
        vm.expectEmit(address(s));
        emit Corporate.Subscribed(1, bob, 50e6, 100e6);
        s.subscribe(1, 50e6, 100e6, block.timestamp + 10);
        vm.stopPrank();

        assertEq(u.balanceOf(bob), 0);
        assertEq(t.available(), 100e6);
        assertEq(s.balanceOf(bob), 50e6);
        assertEq(s.totalSupply(), 350e6);
        assertEq(s.cumulativeIssued(), 350e6);
        assertEq(s.remainingFunding(), 150e6);
        assertEq(s.remainingRewards(), 400e6);
        assertEq(s.unallocated(), 100e6);
        assertEq(s.roundLeft(), 50e6);
        assertEq(s.availableQuota(Corporate.Pool.Funding), 100e6);
        vm.warp(s.closes());
        assertEq(s.availableQuota(Corporate.Pool.Funding), 150e6);
    }

    function testInvalidOrdersDoNotChargeInvestor() public {
        openApprovedRound(2e6);
        u.mint(bob, 250e6);
        vm.startPrank(bob);
        u.approve(address(s), 250e6);
        uint256 deadline = block.timestamp + 120;
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.subscribe(2, 50e6, 100e6, deadline);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.subscribe(1, 0, 100e6, deadline);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.subscribe(1, 101e6, 202e6, deadline);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.subscribe(1, 50e6, 100e6 - 1, deadline);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.subscribe(1, 50e6, 100e6, block.timestamp);
        vm.warp(s.closes());
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.subscribe(1, 50e6, 100e6, deadline);
        vm.stopPrank();

        assertEq(u.balanceOf(bob), 250e6);
        assertEq(u.allowance(bob, address(s)), 250e6);
        assertEq(s.roundLeft(), 100e6);
        assertEq(s.remainingFunding(), 200e6);
        assertEq(s.totalSupply(), 300e6);
        assertEq(t.available(), 0);
    }

    function testInsufficientApprovalRollsBackQuota() public {
        openApprovedRound(2e6);
        u.mint(bob, 100e6);
        vm.startPrank(bob);
        u.approve(address(s), 99e6);
        vm.expectRevert(
            abi.encodeWithSelector(
                IERC20Errors.ERC20InsufficientAllowance.selector, address(s), 99e6, 100e6
            )
        );
        s.subscribe(1, 50e6, 100e6, block.timestamp + 10);
        vm.stopPrank();
        assertEq(s.roundLeft(), 100e6);
        assertEq(s.remainingFunding(), 200e6);
        assertEq(s.balanceOf(bob), 0);
        assertEq(u.balanceOf(bob), 100e6);
        assertEq(t.available(), 0);
    }

    function testFractionalPaymentRoundsUp() public {
        openApprovedRound(1);
        u.mint(bob, 1);
        vm.startPrank(bob);
        u.approve(address(s), 1);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.subscribe(1, 1, 0, block.timestamp + 10);
        s.subscribe(1, 1, 1, block.timestamp + 10);
        vm.stopPrank();
        assertEq(s.balanceOf(bob), 1);
        assertEq(t.available(), 1);
    }

    function testSoldOutRoundCannotFillStaleOrders() public {
        openApprovedRound(2e6);
        u.mint(bob, 202e6);
        vm.startPrank(bob);
        u.approve(address(s), 202e6);
        uint256 deadline = block.timestamp + 7 days;
        s.subscribe(1, 100e6, 200e6, deadline);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.subscribe(1, 1e6, 2e6, deadline);
        vm.stopPrank();

        openApprovedRound(1e6);
        assertEq(s.round(), 2);
        vm.prank(bob);
        vm.expectRevert(Corporate.InvalidInput.selector);
        s.subscribe(1, 1e6, 2e6, deadline);
        assertEq(s.roundLeft(), 100e6);
        assertEq(t.available(), 200e6);
    }
}
