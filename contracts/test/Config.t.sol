// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";
import {LifecycleTest} from "./Lifecycle.t.sol";
import {ContribShare} from "../src/ContribShare.sol";

contract ConfigTest is LifecycleTest {
    function testDefaultPlan() public {
        ContribShare.Plan memory p = ContribShare.Plan(
            10_000_000e6, alice, 3_000_000e6, 1_000_000e6, 1_000_000e6, 5_000_000e6
        );
        s.validatePlan(p);
        assertEq(s.maxSupply(), 0);

        vm.expectEmit(true, false, false, true, address(s));
        emit ContribShare.Configured(alice, p.cap);
        s.configure(p);

        assertEq(s.maxSupply(), p.cap);
        assertEq(s.founder(), alice);
        assertEq(s.remainingFounder(), p.initial);
        assertEq(s.remainingRewards(), p.incentive);
        assertEq(s.remainingFunding(), p.funding);
        assertEq(s.unallocated(), p.unallocated);
        assertEq(s.cumulativeIssued(), 0);
        assertEq(s.totalSupply(), 0);
        assertEq(u.balanceOf(address(t)), 0);
    }

    function testOnlyOwnerCanConfigureOnce() public {
        ContribShare.Plan memory p = ContribShare.Plan(1000e6, alice, 300e6, 400e6, 200e6, 100e6);
        vm.prank(bob);
        vm.expectRevert(abi.encodeWithSelector(Ownable.OwnableUnauthorizedAccount.selector, bob));
        s.configure(p);

        s.configure(p);
        p.founder = bob;
        vm.expectRevert(ContribShare.InvalidInput.selector);
        s.configure(p);
        assertEq(s.founder(), alice);
        assertEq(s.maxSupply(), 1000e6);
        assertEq(
            s.remainingFounder() + s.remainingRewards() + s.remainingFunding() + s.unallocated(),
            s.maxSupply()
        );
        assertEq(s.totalSupply(), 0);
    }

    function testRejectedPlanCanBeCorrected() public {
        ContribShare.Plan memory p = ContribShare.Plan(1000e6, alice, 300e6, 400e6, 200e6, 99e6);
        vm.expectRevert(ContribShare.InvalidInput.selector);
        s.configure(p);
        assertEq(s.maxSupply(), 0);
        assertEq(s.founder(), address(0));

        p.unallocated = 100e6;
        s.configure(p);
        assertEq(s.unallocated(), 100e6);
    }
}
