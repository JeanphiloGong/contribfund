// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {LifecycleTest} from "./Lifecycle.t.sol";
import {Corporate} from "../src/templates/corporate/Corporate.sol";

contract FoundersTest is LifecycleTest {
    function testDefaultPlanKeepsFounderAfterHandover() public {
        Corporate p = new Corporate(
            "jean/Ichigo",
            "Ichigo@jean",
            address(u),
            address(this),
            Corporate.Plan(10_000_000e6, 3_000_000e6, 1_000_000e6, 1_000_000e6, 5_000_000e6),
            ""
        );
        p.transferOwnership(alice);
        vm.prank(alice);
        p.acceptOwnership();
        assertEq(p.founder(), address(this));
        assertEq(p.totalSupply(), 3_000_000e6);
        assertEq(p.balanceOf(address(this)), p.totalSupply());
        assertEq(p.balanceOf(alice), 0);
        assertEq(
            p.cumulativeIssued() + p.remainingRewards() + p.remainingFunding() + p.unallocated(),
            p.maxSupply()
        );
        vm.roll(block.number + 1);
        assertEq(
            p.eligibleAt(address(this), uint48(block.number - 1)),
            p.outstandingAt(uint48(block.number - 1))
        );
    }
}
