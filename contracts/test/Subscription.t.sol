// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {Test} from "forge-std/Test.sol";
import {AccessCoin} from "./AccessTerms.t.sol";
import {ISubscription} from "../src/sdk/ISubscription.sol";
import {Subscription} from "../src/templates/access/Subscription.sol";

contract SubscriptionTest is Test {
    function testRejectsInvalidConfiguration() public {
        AccessCoin coin = new AccessCoin();

        vm.expectRevert();
        new Subscription(address(coin), address(99), 0, 30 days);
        vm.expectRevert();
        new Subscription(address(coin), address(99), 5e6, 0);
        vm.expectRevert();
        new Subscription(address(coin), address(0), 5e6, 30 days);
        vm.expectRevert();
        new Subscription(address(1), address(99), 5e6, 30 days);
    }

    function testUsesConfiguredPriceAndPeriod() public {
        AccessCoin coin = new AccessCoin();
        address treasury = address(99);
        Subscription policy = new Subscription(address(coin), treasury, 5e6, 30 days);

        assertEq(policy.paymentToken(), address(coin));
        assertEq(policy.treasury(), treasury);
        assertEq(policy.price(), 5e6);
        assertEq(policy.duration(), 30 days);

        coin.mint(address(this), policy.price());
        coin.approve(address(policy), policy.price());
        uint256 expectedUntil = block.timestamp + 30 days;
        vm.expectEmit(true, true, true, true);
        emit ISubscription.Paid(bytes32("first"), address(this), 5e6, expectedUntil);
        policy.subscribe(bytes32("first"));

        assertEq(coin.balanceOf(treasury), 5e6);
        assertEq(policy.expiresAt(address(this)), expectedUntil);
        assertTrue(policy.hasAccess(address(this)));
        assertFalse(policy.hasAccess(address(1)));
    }

    function testEarlyRenewalKeepsRemainingTime() public {
        AccessCoin coin = new AccessCoin();
        Subscription policy = new Subscription(address(coin), address(99), 5e6, 30 days);
        coin.mint(address(this), 10e6);
        coin.approve(address(policy), 10e6);

        policy.subscribe(bytes32("first"));
        uint256 first = policy.expiresAt(address(this));
        vm.warp(block.timestamp + 10 days);
        policy.subscribe(bytes32("renewal"));

        assertEq(policy.expiresAt(address(this)), first + 30 days);
        assertEq(coin.balanceOf(address(99)), 10e6);
    }

    function testExpiredSubscriptionStartsFromPaymentTime() public {
        AccessCoin coin = new AccessCoin();
        Subscription policy = new Subscription(address(coin), address(99), 2e6, 7 days);
        coin.mint(address(this), 4e6);
        coin.approve(address(policy), 4e6);

        policy.subscribe(bytes32("first"));
        uint256 first = policy.expiresAt(address(this));
        vm.warp(first);
        assertFalse(policy.hasAccess(address(this)));

        uint256 paidAt = block.timestamp;
        policy.subscribe(bytes32("second"));
        assertEq(policy.expiresAt(address(this)), paidAt + 7 days);
        assertEq(coin.balanceOf(address(99)), 4e6);
    }

    function testPaymentFailureDoesNotConsumeOrderOrExtendAccess() public {
        AccessCoin coin = new AccessCoin();
        Subscription policy = new Subscription(address(coin), address(99), 5e6, 30 days);
        coin.mint(address(this), 4e6);
        coin.approve(address(policy), 4e6);

        vm.expectRevert();
        policy.subscribe(bytes32("retry"));
        assertEq(policy.expiresAt(address(this)), 0);
        assertEq(coin.balanceOf(address(99)), 0);

        coin.mint(address(this), 1e6);
        coin.approve(address(policy), 5e6);
        policy.subscribe(bytes32("retry"));
        assertTrue(policy.hasAccess(address(this)));
        assertEq(coin.balanceOf(address(99)), 5e6);
    }

    function testOrderCannotBeReusedButActiveUserCanRenewWithNewOrder() public {
        AccessCoin coin = new AccessCoin();
        Subscription policy = new Subscription(address(coin), address(99), 1e6, 30 days);
        coin.mint(address(this), 3e6);
        coin.approve(address(policy), 3e6);

        policy.subscribe(bytes32("one"));
        vm.expectRevert();
        policy.subscribe(bytes32("one"));

        policy.subscribe(bytes32("two"));
        assertEq(coin.balanceOf(address(99)), 2e6);
    }
}
