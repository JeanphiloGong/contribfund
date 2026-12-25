// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {LifecycleTest} from "./Lifecycle.t.sol";
import {stdStorage, StdStorage} from "forge-std/StdStorage.sol";

contract CashTest is LifecycleTest {
    using stdStorage for StdStorage;

    function testCash() public {
        assertEq(t.available(), 0);
        u.mint(address(t), 8e6);
        assertEq(t.committed(), 0);
        assertEq(t.available(), 8e6);
        assertEq(s.totalSupply(), 300e6);
    }

    function testAvailableExcludesCommittedCash() public {
        u.mint(address(t), 100e6);
        // Simulate existing buyback and dividend commitments before their entry points are added.
        stdstore.target(address(t)).sig(t.committed.selector).checked_write(59e6);
        assertEq(t.available(), 41e6);
        assertEq(u.balanceOf(address(t)), 100e6);
    }
}
