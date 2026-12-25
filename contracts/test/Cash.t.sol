// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {LifecycleTest} from "./Lifecycle.t.sol";

contract CashTest is LifecycleTest {
    function testCash() public {
        assertEq(t.available(), 0);
        u.mint(address(t), 8e6);
        assertEq(t.committed(), 0);
        assertEq(t.available(), 8e6);
        assertEq(s.totalSupply(), 300e6);
    }

    function testAvailableExcludesCommittedCash() public {
        u.mint(address(t), 100e6);
        t.approveBuyback("bid", alice, 10e6, 59e6, block.timestamp + 60);
        assertEq(t.available(), 41e6);
        assertEq(u.balanceOf(address(t)), 100e6);
    }
}
