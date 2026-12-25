// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {LifecycleTest, Asset} from "./Lifecycle.t.sol";
import {Corporate} from "../src/templates/corporate/Corporate.sol";
import {SpotBook} from "../src/market/SpotBook.sol";

contract SpotBookTest is LifecycleTest {
    SpotBook internal book;

    function prepareMarket() internal {
        s.configure(Corporate.Plan(1000e6, address(this), 300e6, 400e6, 200e6, 100e6));
        s.issueFounders();
        s.setRewardExecutor(address(0xE1));
        s.reserveReward("pr", alice, 50e6);
        vm.prank(address(0xE1));
        s.releaseReward("pr", "merge");
        book = new SpotBook(s, u, address(this));
        book.setOpen(true);
        u.mint(bob, 30e6);
    }

    function testAssetPairAndAdmission() public {
        prepareMarket();
        vm.expectRevert();
        new SpotBook(s, s, address(this));
        vm.expectRevert();
        new SpotBook(s, Asset(bob), address(this));
        vm.prank(alice);
        vm.expectRevert();
        book.setOpen(false);
    }

    function testRejectedOrdersDoNotUseNonceOrFunds() public {
        prepareMarket();
        uint256 expiry = block.timestamp + 60;
        vm.startPrank(bob);
        vm.expectRevert();
        book.place(true, 10, 3e6, expiry, 0);
        u.approve(address(book), 30e6);
        vm.expectRevert();
        book.place(true, 0, 3e6, expiry, 0);
        vm.expectRevert();
        book.place(true, 10, 0, expiry, 0);
        vm.expectRevert();
        book.place(true, 10, 3e6, block.timestamp, 0);
        vm.stopPrank();
        assertEq(book.nonce(bob), 0);
        assertEq(book.count(), 0);
        assertEq(u.balanceOf(bob), 30e6);
    }

    function placeSale() internal returns (uint256 ask) {
        vm.startPrank(alice);
        s.approve(address(book), 10e6);
        ask = book.place(false, 10, 3e6, block.timestamp + 60, 0);
        vm.stopPrank();
    }

    function placeBid(uint256 lots, uint256 price, uint256 seq) internal returns (uint256 bid) {
        vm.startPrank(bob);
        u.approve(address(book), lots * price);
        bid = book.place(true, lots, price, block.timestamp + 60, seq);
        vm.stopPrank();
    }

    function testRewardSale() public {
        prepareMarket();
        uint256 ask = placeSale();
        uint256 bid = placeBid(10, 3e6, 0);
        vm.expectEmit(address(book));
        emit SpotBook.Traded(bid, ask, bob, alice, 10, 3e6);
        book.matchOrders(bid, ask);
        vm.expectRevert();
        book.matchOrders(bid, ask);
        assertEq(s.balanceOf(alice), 40e6);
        assertEq(s.balanceOf(bob), 10e6);
        assertEq(u.balanceOf(alice), 30e6);
        assertEq(u.balanceOf(bob), 0);
        assertEq(s.totalSupply(), 350e6);
        assertEq(u.balanceOf(address(t)), 0);
        assertTrue(s.contributionIssued("merge"));
    }

    function testPartialFillRefundsPriceDifferenceAndOnlyUnsoldShares() public {
        prepareMarket();
        uint256 ask = placeSale();
        uint256 bid = placeBid(4, 4e6, 0);
        book.matchOrders(bid, ask);
        assertEq(s.balanceOf(bob), 4e6);
        assertEq(u.balanceOf(alice), 12e6);
        assertEq(u.balanceOf(bob), 18e6);
        book.setOpen(false);
        vm.prank(bob);
        vm.expectRevert();
        book.cancel(ask);
        vm.prank(alice);
        book.cancel(ask);
        assertEq(s.balanceOf(alice), 46e6);
        assertEq(s.balanceOf(address(book)), 0);
        assertEq(u.balanceOf(address(book)), 0);
        vm.expectRevert();
        book.cancel(ask);
    }

    function testExpiredOrdersRefundOriginalOwners() public {
        prepareMarket();
        uint256 ask = placeSale();
        uint256 bid = placeBid(10, 3e6, 0);
        vm.warp(block.timestamp + 60);
        vm.expectRevert();
        book.matchOrders(bid, ask);
        book.cancel(ask);
        book.cancel(bid);
        assertEq(s.balanceOf(alice), 50e6);
        assertEq(u.balanceOf(bob), 30e6);
    }

    function testBestPriceThenEarliestOrder() public {
        prepareMarket();
        uint256 ask = placeSale();
        uint256 low = placeBid(1, 3e6, 0);
        uint256 first = placeBid(1, 4e6, 1);
        uint256 second = placeBid(1, 4e6, 2);
        vm.expectRevert();
        book.matchOrders(low, ask);
        book.matchOrders(first, ask);
        assertEq(book.best(true), second);
    }

    function testShortPaymentRollsBackBothOrders() public {
        prepareMarket();
        uint256 ask = placeSale();
        uint256 bid = placeBid(10, 3e6, 0);
        vm.mockCall(address(u), abi.encodeCall(u.transfer, (alice, 30e6)), abi.encode(true));
        vm.expectRevert();
        book.matchOrders(bid, ask);
        assertEq(s.balanceOf(bob), 0);
        assertEq(u.balanceOf(alice), 0);
        assertEq(s.balanceOf(address(book)), 10e6);
        assertEq(u.balanceOf(address(book)), 30e6);
        vm.clearMockedCalls();
        book.matchOrders(bid, ask);
        assertEq(s.balanceOf(bob), 10e6);
        assertEq(u.balanceOf(alice), 30e6);
    }
}
