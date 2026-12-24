// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {Test} from "forge-std/Test.sol";
import {IERC20Errors} from "@openzeppelin/contracts/interfaces/draft-IERC6093.sol";
import {Asset} from "./Lifecycle.t.sol";
import {Exchange} from "../src/market/Exchange.sol";

contract ExchangeTest is Test {
    Asset internal share;
    Asset internal cash;
    Exchange internal exchange;
    address internal bob = address(0xB);

    function setUp() public {
        share = new Asset();
        cash = new Asset();
        exchange = new Exchange(share, cash);
        share.mint(address(this), 30e6);
        cash.mint(bob, 60e6);
    }

    function testRejectInvalidAssetPair() public {
        vm.expectRevert(Exchange.InvalidOrder.selector);
        new Exchange(share, share);
        vm.expectRevert(Exchange.InvalidOrder.selector);
        new Exchange(Asset(bob), cash);
        vm.expectRevert(Exchange.InvalidOrder.selector);
        new Exchange(share, Asset(bob));
    }

    function testPaymentFailureLeavesSharesAndOrderIntact() public {
        share.approve(address(exchange), 30e6);
        uint256 id = exchange.list(bob, 30e6, 60e6, block.timestamp + 30);
        vm.expectRevert(
            abi.encodeWithSelector(
                IERC20Errors.ERC20InsufficientAllowance.selector, address(exchange), 0, 60e6
            )
        );
        vm.prank(bob);
        exchange.settle(id);
        assertEq(share.balanceOf(address(this)), 30e6);
        assertEq(share.balanceOf(bob), 0);
        exchange.cancel(id);
    }

    function testSettlement() public {
        uint256 expiry = block.timestamp + 30;
        vm.expectEmit(address(exchange));
        emit Exchange.Listed(1, address(this), bob, 30e6, 60e6, expiry);
        uint256 id = exchange.list(bob, 30e6, 60e6, expiry);
        vm.prank(bob);
        cash.approve(address(exchange), 60e6);

        // The cash transfer succeeds first, but the seller has not approved the shares.
        vm.expectRevert(
            abi.encodeWithSelector(
                IERC20Errors.ERC20InsufficientAllowance.selector, address(exchange), 0, 30e6
            )
        );
        vm.prank(bob);
        exchange.settle(id);
        assertEq(cash.balanceOf(bob), 60e6);
        assertEq(cash.balanceOf(address(this)), 0);
        assertEq(cash.allowance(bob, address(exchange)), 60e6);
        assertEq(share.balanceOf(address(this)), 30e6);
        assertEq(share.balanceOf(bob), 0);

        share.approve(address(exchange), 30e6);
        vm.expectEmit(address(exchange));
        emit Exchange.Filled(id, address(this), bob, 30e6, 60e6);
        vm.prank(bob);
        exchange.settle(id);
        assertEq(cash.balanceOf(bob), 0);
        assertEq(cash.balanceOf(address(this)), 60e6);
        assertEq(share.balanceOf(address(this)), 0);
        assertEq(share.balanceOf(bob), 30e6);

        vm.expectRevert(Exchange.InvalidOrder.selector);
        vm.prank(bob);
        exchange.settle(id);
    }

    function testOnlySellerCanCancelAndOnlyBuyerCanSettle() public {
        uint256 id = exchange.list(bob, 1e6, 2e6, block.timestamp + 30);
        vm.expectRevert(Exchange.InvalidOrder.selector);
        exchange.settle(id);
        vm.expectRevert(Exchange.InvalidOrder.selector);
        vm.prank(bob);
        exchange.cancel(id);

        vm.expectEmit(address(exchange));
        emit Exchange.Cancelled(id);
        exchange.cancel(id);
        vm.expectRevert(Exchange.InvalidOrder.selector);
        vm.prank(bob);
        exchange.settle(id);
    }

    function testCannotSettleAtExpiry() public {
        uint256 expiry = block.timestamp + 30;
        uint256 id = exchange.list(bob, 1e6, 2e6, expiry);
        vm.warp(expiry);
        vm.expectRevert(Exchange.InvalidOrder.selector);
        vm.prank(bob);
        exchange.settle(id);
    }

    function testInvalidTermsDoNotCreateOrders() public {
        uint256 expiry = block.timestamp + 30;
        vm.expectRevert(Exchange.InvalidOrder.selector);
        exchange.list(address(0), 1, 1, expiry);
        vm.expectRevert(Exchange.InvalidOrder.selector);
        exchange.list(address(this), 1, 1, expiry);
        vm.expectRevert(Exchange.InvalidOrder.selector);
        exchange.list(bob, 0, 1, expiry);
        vm.expectRevert(Exchange.InvalidOrder.selector);
        exchange.list(bob, 1, 0, expiry);
        vm.expectRevert(Exchange.InvalidOrder.selector);
        exchange.list(bob, 1, 1, block.timestamp);
        assertEq(exchange.sequence(), 0);
    }
}
