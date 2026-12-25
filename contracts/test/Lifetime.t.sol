// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {Test} from "forge-std/Test.sol";
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {AccessCoin} from "./AccessTerms.t.sol";
import {ILifetime} from "../src/sdk/ILifetime.sol";
import {Lifetime} from "../src/templates/access/Lifetime.sol";

contract LifetimeTest is Test {
    function testRejectsInvalidConfiguration() public {
        AccessCoin coin = new AccessCoin();

        vm.expectRevert();
        new Lifetime(address(coin), address(99), 0);
        vm.expectRevert();
        new Lifetime(address(coin), address(0), 8e6);
        vm.expectRevert();
        new Lifetime(address(1), address(99), 8e6);
    }

    function testUsesConfiguredPriceAndGrantsLifetimeAccess() public {
        AccessCoin coin = new AccessCoin();
        address treasury = address(99);
        Lifetime policy = new Lifetime(address(coin), treasury, 8e6);

        assertEq(policy.paymentToken(), address(coin));
        assertEq(policy.treasury(), treasury);
        assertEq(policy.price(), 8e6);
        assertFalse(policy.hasAccess(address(this)));

        coin.mint(address(this), policy.price());
        coin.approve(address(policy), policy.price());
        vm.expectEmit(true, true, false, true, address(policy));
        emit ILifetime.Paid("first", address(this), 8e6, 0);
        policy.purchase("first");

        assertEq(coin.balanceOf(treasury), 8e6);
        assertTrue(policy.hasAccess(address(this)));
        assertFalse(policy.hasAccess(address(1)));
    }

    function testAccessSurvivesTimeAndCannotPurchaseAgain() public {
        AccessCoin coin = new AccessCoin();
        Lifetime policy = new Lifetime(address(coin), address(99), 3e6);
        coin.mint(address(this), 6e6);
        coin.approve(address(policy), 6e6);

        policy.purchase("first");
        vm.warp(block.timestamp + 365 days);
        assertTrue(policy.hasAccess(address(this)));

        vm.expectRevert();
        policy.purchase("first");
        vm.expectRevert();
        policy.purchase("second");
        assertEq(coin.balanceOf(address(99)), 3e6);
    }

    function testPaymentFailureDoesNotConsumeOrderOrGrantAccess() public {
        AccessCoin coin = new AccessCoin();
        Lifetime policy = new Lifetime(address(coin), address(99), 8e6);
        coin.mint(address(this), 7e6);
        coin.approve(address(policy), 7e6);

        vm.expectRevert();
        policy.purchase("retry");
        assertFalse(policy.hasAccess(address(this)));
        assertEq(coin.balanceOf(address(99)), 0);

        coin.mint(address(this), 1e6);
        coin.approve(address(policy), 8e6);
        policy.purchase("retry");
        assertTrue(policy.hasAccess(address(this)));
        assertEq(coin.balanceOf(address(99)), 8e6);
    }

    function testDifferentWalletNeedsItsOwnPurchase() public {
        AccessCoin coin = new AccessCoin();
        Lifetime policy = new Lifetime(address(coin), address(99), 8e6);
        address bob = address(0xB);
        coin.mint(address(this), 8e6);
        coin.approve(address(policy), 8e6);

        vm.expectRevert();
        policy.purchase(bytes32(0));
        policy.purchase("alice");
        assertFalse(policy.hasAccess(bob));
        assertTrue(policy.hasAccess(address(this)));
    }

    function testSameWalletMustPayEachProjectSeparately() public {
        AccessCoin coin = new AccessCoin();
        Lifetime first = new Lifetime(address(coin), address(99), 8e6);
        Lifetime second = new Lifetime(address(coin), address(88), 3e6);
        coin.mint(address(this), 11e6);

        coin.approve(address(first), 8e6);
        first.purchase("order");
        assertFalse(second.hasAccess(address(this)));
        coin.approve(address(second), 3e6);
        second.purchase("order");

        assertTrue(first.hasAccess(address(this)));
        assertTrue(second.hasAccess(address(this)));
        assertEq(coin.balanceOf(address(99)), 8e6);
        assertEq(coin.balanceOf(address(88)), 3e6);
    }

    function testMissingTreasuryReceiptRollsBackPurchase() public {
        AccessCoin coin = new AccessCoin();
        address treasury = address(99);
        Lifetime policy = new Lifetime(address(coin), treasury, 8e6);
        coin.mint(address(this), 8e6);
        coin.approve(address(policy), 8e6);

        vm.mockCall(
            address(coin),
            abi.encodeCall(IERC20.transferFrom, (address(this), treasury, 8e6)),
            abi.encode(true)
        );
        vm.expectRevert();
        policy.purchase("retry");
        assertFalse(policy.hasAccess(address(this)));
        assertEq(coin.balanceOf(treasury), 0);

        vm.clearMockedCalls();
        policy.purchase("retry");
        assertTrue(policy.hasAccess(address(this)));
        assertEq(coin.balanceOf(treasury), 8e6);
    }
}
