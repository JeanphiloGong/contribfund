// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {LifecycleTest, Asset} from "@corporate/test/Lifecycle.t.sol";
import {SpotBook} from "../src/market/SpotBook.sol";
import {ContribShare} from "@contribfund/sdk/share/ContribShare.sol";

contract TwoDecimalShare is ContribShare {
    constructor() ContribShare("Other", "TWO", 2, msg.sender) {}
}

contract ListingTest is LifecycleTest {
    SpotBook internal book;

    function market() internal {
        book = new SpotBook(s, u, address(this));
    }

    function testPair() public {
        market();
        Asset other = new Asset();
        assertEq(other.symbol(), u.symbol());
        assertNotEq(address(other), address(u));

        SpotBook second = new SpotBook(s, other, address(this));
        assertEq(address(book.share()), address(s));
        assertEq(address(book.quote()), address(u));
        assertEq(address(second.share()), address(s));
        assertEq(address(second.quote()), address(other));
        assertEq(address(s.settlementToken()), address(u));
        assertFalse(book.open());
        assertFalse(second.open());
    }

    function testUnsupportedPairs() public {
        TwoDecimalShare two = new TwoDecimalShare();
        assertEq(two.decimals(), 2);
        vm.expectRevert();
        new SpotBook(s, s, address(this));
        vm.expectRevert();
        new SpotBook(two, u, address(this));
        vm.expectRevert();
        new SpotBook(s, two, address(this));
    }
}
