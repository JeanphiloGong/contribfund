// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {LifecycleTest} from "./Lifecycle.t.sol";
import {ContribShare} from "../src/ContribShare.sol";

contract PlanTest is LifecycleTest {
    function testAllocationMustMatchCap() public {
        ContribShare.Plan memory p = ContribShare.Plan(1000e6, alice, 300e6, 400e6, 200e6, 100e6);
        s.validatePlan(p);
        p.unallocated--;
        vm.expectRevert(ContribShare.InvalidInput.selector);
        s.validatePlan(p);
        p.unallocated += 2;
        vm.expectRevert(ContribShare.InvalidInput.selector);
        s.validatePlan(p);
    }

    function testOnlyFounderAndIncentiveRequirePositiveAmounts() public {
        s.validatePlan(ContribShare.Plan(1000e6, alice, 300e6, 700e6, 0, 0));
        vm.expectRevert(ContribShare.InvalidInput.selector);
        s.validatePlan(ContribShare.Plan(1000e6, alice, 0, 1000e6, 0, 0));
        vm.expectRevert(ContribShare.InvalidInput.selector);
        s.validatePlan(ContribShare.Plan(1000e6, alice, 1000e6, 0, 0, 0));
    }

    function testInvalidFounder() public {
        address[3] memory invalid = [address(0), address(s), address(t)];
        for (uint256 i; i < invalid.length; ++i) {
            vm.expectRevert(ContribShare.InvalidInput.selector);
            s.validatePlan(ContribShare.Plan(1000e6, invalid[i], 300e6, 700e6, 0, 0));
        }
    }

    function testCapFitsHistoricalBalances() public {
        uint256 limit = type(uint208).max;
        s.validatePlan(ContribShare.Plan(limit, alice, limit - 1, 1, 0, 0));
        vm.expectRevert(ContribShare.InvalidInput.selector);
        s.validatePlan(ContribShare.Plan(limit + 1, alice, limit, 1, 0, 0));
    }
}
