// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {Test} from "forge-std/Test.sol";
import {Asset} from "./Lifecycle.t.sol";
import {DAO} from "../src/templates/dao/DAO.sol";
import {GovernedInventory} from "../src/templates/community/GovernedInventory.sol";

contract DAOTest is Test {
    DAO dao;
    Asset cash;
    address alice = address(0xA);
    address bob = address(0xB);

    function setUp() public {
        cash = new Asset();
        dao = new DAO(address(this), cash);
        dao.delegate(address(this));
        vm.roll(block.number + 1);
    }

    function testDelegationAndTransferDoNotReuseVotes() public {
        uint48 beforeTransfer = uint48(block.number - 1);
        uint256 id = dao.proposeListing(address(this), 1, bob);
        dao.vote(id, true);
        dao.transfer(alice, 1_200_000e6);
        vm.prank(alice);
        dao.delegate(bob);
        vm.roll(block.number + 1);
        assertEq(dao.votesAt(address(this), beforeTransfer), 2_000_000e6);
        assertEq(dao.votesAt(bob, beforeTransfer), 0);
        assertEq(dao.votesAt(bob, uint48(block.number - 1)), 1_200_000e6);
        vm.prank(bob);
        vm.expectRevert();
        dao.vote(id, true);

        vm.startPrank(bob);
        uint256 grant = dao.proposeGrant(GovernedInventory.Pool.Development, alice, 10e6);
        dao.vote(grant, true);
        vm.stopPrank();
        vm.warp(block.timestamp + 2 days);
        dao.execute(grant);
        dao.execute(id);
        assertTrue(dao.canList(address(this), 1, bob));
        assertEq(dao.balanceOf(alice), 1_200_010e6);
        assertEq(dao.reserves(GovernedInventory.Pool.Development), 4_999_990e6);
        assertEq(dao.totalSupply(), 10_000_000e6);
    }

    function testUndelegatedCirculationCountsTowardsMajority() public {
        dao.transfer(alice, 1_000_000e6);
        vm.roll(block.number + 1);
        cash.mint(address(dao.treasury()), 100e6);
        uint256 id = dao.proposePayment(bob, 10e6);
        dao.vote(id, true);
        vm.warp(block.timestamp + 2 days);
        vm.expectRevert();
        dao.execute(id);
        assertEq(cash.balanceOf(bob), 0);
    }
}
