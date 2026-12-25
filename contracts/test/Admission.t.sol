// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";
import {LifecycleTest, Asset} from "@corporate/test/Lifecycle.t.sol";
import {SpotBook} from "../src/market/SpotBook.sol";

contract FeeAsset is Asset {
    function _update(address from, address to, uint256 amount) internal override {
        uint256 fee = from == address(0) ? 0 : amount / 5;
        super._update(from, to, amount - fee);
        if (fee > 0) super._update(from, address(0), fee);
    }
}

contract AdmissionTest is LifecycleTest {
    function testFeeAssetStaysClosed() public {
        FeeAsset token = new FeeAsset();
        SpotBook candidate = new SpotBook(token, u, address(this));
        token.mint(alice, 10e6);
        vm.prank(alice);
        token.transfer(bob, 10e6);
        assertEq(token.balanceOf(alice), 0);
        assertEq(token.balanceOf(bob), 8e6);
        assertFalse(candidate.open());
    }

    function testShortDepositRevertsEvenIfReviewerOpensMarket() public {
        FeeAsset token = new FeeAsset();
        SpotBook candidate = new SpotBook(token, u, address(this));
        candidate.setOpen(true);
        token.mint(alice, 10e6);
        vm.startPrank(alice);
        token.approve(address(candidate), 10e6);
        vm.expectRevert();
        candidate.place(false, 10, 3e6, block.timestamp + 60, 0);
        vm.stopPrank();

        assertEq(token.balanceOf(alice), 10e6);
        assertEq(token.balanceOf(address(candidate)), 0);
        assertEq(candidate.count(), 0);
        assertEq(candidate.nonce(alice), 0);
    }

    function testPause() public {
        SpotBook book = new SpotBook(s, u, alice);
        SpotBook second = new SpotBook(s, new Asset(), alice);
        vm.expectRevert(
            abi.encodeWithSelector(Ownable.OwnableUnauthorizedAccount.selector, address(this))
        );
        book.setOpen(true);

        vm.expectEmit(address(book));
        emit SpotBook.TradingStatus(true);
        vm.prank(alice);
        book.setOpen(true);
        assertTrue(book.open());
        assertFalse(second.open());

        vm.expectRevert(abi.encodeWithSelector(Ownable.OwnableUnauthorizedAccount.selector, bob));
        vm.prank(bob);
        book.setOpen(false);
        assertTrue(book.open());

        vm.expectEmit(address(book));
        emit SpotBook.TradingStatus(false);
        vm.prank(alice);
        book.setOpen(false);
        assertFalse(book.open());
        assertEq(s.owner(), address(this));
    }
}
