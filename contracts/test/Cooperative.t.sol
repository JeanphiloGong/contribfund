// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {Test} from "forge-std/Test.sol";
import {Asset} from "./Lifecycle.t.sol";
import {Cooperative} from "../src/templates/cooperative/Cooperative.sol";
import {
    GovernedInventory,
    CommunityTreasury
} from "../src/templates/community/GovernedInventory.sol";

contract CooperativeTest is Test {
    Cooperative coop;
    Asset cash;
    address alice = address(0xA);
    address bob = address(0xB);

    function setUp() public {
        cash = new Asset();
        coop = new Cooperative(address(this), cash);
        vm.roll(block.number + 1);
    }

    function testMembershipIsIndependentOfBalance() public {
        coop.transfer(bob, 1_500_000e6);
        vm.roll(block.number + 1);
        uint48 h = uint48(block.number - 1);
        assertEq(coop.votesAt(bob, h), 0);
        assertEq(coop.votesAt(address(this), h), 1);
        uint256 join = coop.proposeMembership(alice, true);
        vm.prank(bob);
        vm.expectRevert();
        coop.vote(join, true);
        coop.vote(join, true);
        vm.expectRevert();
        coop.vote(join, true);
        vm.warp(block.timestamp + 2 days);
        coop.execute(join);
        assertEq(coop.votesAt(alice, h), 0);
        vm.roll(block.number + 1);
        assertEq(coop.votesAt(alice, uint48(block.number - 1)), 1);

        uint256 leave = coop.proposeMembership(alice, false);
        coop.vote(leave, true);
        vm.warp(block.timestamp + 2 days);
        vm.expectRevert();
        coop.execute(leave);
    }

    function testMembersApproveCashAndListing() public {
        CommunityTreasury vault = coop.treasury();
        cash.mint(address(vault), 100e6);
        vm.expectRevert();
        vault.pay(bob, 30e6);
        uint256 pay = coop.proposePayment(bob, 30e6);
        uint256 list = coop.proposeListing(address(this), 1, alice);
        coop.vote(pay, true);
        coop.vote(list, true);
        vm.warp(block.timestamp + 1 days);
        vm.expectRevert();
        coop.execute(pay);
        assertFalse(coop.canList(address(this), 1, alice));
        vm.warp(block.timestamp + 1 days);
        vm.prank(bob);
        coop.execute(pay);
        coop.execute(list);
        assertEq(cash.balanceOf(bob), 30e6);
        assertEq(cash.balanceOf(address(coop.treasury())), 70e6);
        assertTrue(coop.canList(address(this), 1, alice));
        assertFalse(coop.canList(address(this), 2, alice));
        assertFalse(coop.canList(address(this), 1, bob));
        assertFalse(coop.canList(address(cash), 1, alice));
        vm.expectRevert();
        coop.execute(pay);
    }

    function testRevocationBlocksEarlierUnexecutedMandate() public {
        uint256 original = coop.proposeListing(address(this), 1, alice);
        uint256 older = coop.proposeListing(address(this), 1, bob);
        uint256 revoke = coop.proposeListing(address(this), 1, address(0));
        coop.vote(original, true);
        coop.vote(older, true);
        coop.vote(revoke, true);
        vm.warp(block.timestamp + 2 days);
        coop.execute(original);
        assertTrue(coop.canList(address(this), 1, alice));
        coop.execute(revoke);
        assertFalse(coop.canList(address(this), 1, alice));
        vm.expectRevert();
        coop.execute(older);
    }

    function testRefillAndGrantCannotSpendSameReserveTwice() public {
        GovernedInventory.Pool pool = GovernedInventory.Pool.Maintenance;
        uint256 refill = coop.proposeRefill(pool, 500_000e6);
        uint256 grant = coop.proposeGrant(pool, bob, 1e6);
        coop.vote(refill, true);
        coop.vote(grant, true);
        vm.warp(block.timestamp + 2 days);
        coop.execute(refill);
        vm.expectRevert();
        coop.execute(grant);
        assertEq(coop.remainingRewards(), 5_500_000e6);
        assertEq(coop.reserves(pool), 0);
        assertEq(coop.balanceOf(address(coop)), 8_500_000e6);
        assertEq(coop.totalSupply(), 10_000_000e6);
    }
}
