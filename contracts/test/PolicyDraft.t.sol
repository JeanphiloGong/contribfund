// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {Test} from "forge-std/Test.sol";
import {ContribSpendingPolicy} from "../src/sdk/ContribSpendingPolicy.sol";

contract PolicyDraftTest is Test, ContribSpendingPolicy {
    constructor() ContribSpendingPolicy(address(1), address(2), address(this)) {}

    function testDraft() public {
        vm.expectRevert();
        this.propose(0, address(3), 30e6, "hosting");
        vm.expectRevert();
        this.propose("inv", address(3), 0, "hosting");
        vm.expectRevert();
        this.propose("inv", treasury, 30e6, "hosting");
        vm.expectRevert();
        this.propose("inv", address(3), 30e6, 0);
        bytes32 invoice = "inv";
        bytes32 purpose = "hosting";
        uint256 id = this.propose(invoice, address(3), 30e6, purpose);
        Proposal memory p = getProposal(id);
        assertEq(id, 1);
        assertEq(p.invoice, invoice);
        assertEq(p.proposer, address(this));
        assertEq(p.to, address(3));
        assertEq(p.amount, 30e6);
        assertEq(p.purpose, purpose);
        assertEq(uint8(p.state), uint8(State.Pending));
        assertFalse(canExecute(id));
        this.cancel(id);
        assertEq(uint8(getProposal(id).state), uint8(State.Cancelled));
        vm.expectRevert();
        this.execute(id);
    }
}
