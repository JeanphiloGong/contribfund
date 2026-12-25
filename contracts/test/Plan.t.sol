// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {LifecycleTest} from "./Lifecycle.t.sol";
import {Corporate} from "../src/templates/corporate/Corporate.sol";

contract PlanTest is LifecycleTest {
    function testInvalidPlansRollback() public {
        vm.expectRevert(Corporate.InvalidInput.selector);
        new Corporate("a", "a", address(u), address(this), Corporate.Plan(10, 1, 8, 0, 0), "");
        vm.expectRevert(Corporate.InvalidInput.selector);
        new Corporate("a", "a", address(u), address(this), Corporate.Plan(10, 1, 10, 0, 0), "");
        vm.expectRevert(Corporate.InvalidInput.selector);
        new Corporate("a", "a", address(u), address(this), Corporate.Plan(10, 0, 10, 0, 0), "");
        vm.expectRevert(Corporate.InvalidInput.selector);
        new Corporate("a", "a", address(u), address(this), Corporate.Plan(10, 10, 0, 0, 0), "");
        uint256 cap = uint256(type(uint208).max) + 1;
        vm.expectRevert(Corporate.InvalidInput.selector);
        new Corporate(
            "a", "a", address(u), address(this), Corporate.Plan(cap, cap - 1, 1, 0, 0), ""
        );
    }

    function testRequiresFounderSignatureForSponsoredDeployment() public {
        vm.expectRevert();
        new Corporate("a", "a", address(u), alice, Corporate.Plan(10, 1, 9, 0, 0), "");
    }

    function testOptionalPoolsAndCapLimit() public {
        uint256 cap = type(uint208).max;
        Corporate p = new Corporate(
            "a", "a", address(u), address(this), Corporate.Plan(cap, cap - 1, 1, 0, 0), ""
        );
        assertEq(p.balanceOf(address(this)), cap - 1);
    }
}
