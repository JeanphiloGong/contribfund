// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {Test} from "forge-std/Test.sol";
import {ISpendingPolicy} from "../src/sdk/ISpendingPolicy.sol";
import {SingleOwner} from "../src/templates/governance/SingleOwner.sol";

contract SingleOwnerTest is Test {
    SingleOwner public spendingPolicy;

    function testDecisions() public {
        SingleOwner p = new SingleOwner(address(this), address(1), address(this));
        spendingPolicy = p;
        vm.prank(address(3));
        vm.expectRevert();
        p.propose("inv", address(2), 30e6, "server");
        uint256 id = p.propose("inv", address(2), 30e6, "server");
        vm.prank(address(3));
        vm.expectRevert();
        p.approve(id);
        vm.prank(address(3));
        vm.expectRevert();
        p.cancel(id);
        vm.prank(address(3));
        vm.expectRevert();
        p.reject(id);
        p.reject(id);
        assertEq(uint8(p.getProposal(id).state), uint8(ISpendingPolicy.State.Rejected));
        vm.expectRevert();
        p.approve(id);
        id = p.propose("inv", address(2), 30e6, "server");
        p.cancel(id);
        vm.expectRevert();
        p.approve(id);
        id = p.propose("inv", address(2), 30e6, "server");
        p.approve(id);
        assertTrue(p.canExecute(id));
        vm.expectRevert();
        p.reject(id);
    }
}
