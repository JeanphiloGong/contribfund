// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {stdStorage, StdStorage} from "forge-std/StdStorage.sol";
import {ISpendingPolicy} from "../src/sdk/ISpendingPolicy.sol";
import {Corporate} from "../src/templates/corporate/Corporate.sol";
import {LifecycleTest} from "./Lifecycle.t.sol";
import {SingleOwner} from "../src/templates/governance/SingleOwner.sol";
import {CorporateTreasury} from "../src/templates/corporate/CorporateTreasury.sol";

contract SpendTest is LifecycleTest {
    using stdStorage for StdStorage;

    function testInvoice() public {
        SingleOwner p = SingleOwner(address(t.spendingPolicy()));
        assertEq(p.treasury(), address(t));
        assertEq(p.asset(), address(u));
        u.mint(address(this), 100e6);
        u.approve(address(t), 100e6);
        t.receiveIncome(CorporateTreasury.Source.Operations, 100e6);
        uint256 id = p.propose("server", alice, 30e6, "cloud");
        vm.expectRevert();
        t.pay(id, "server", alice, 30e6);
        vm.expectRevert();
        p.execute(id);
        p.approve(id);
        assertEq(t.available(), 100e6);
        vm.expectEmit(address(t));
        emit CorporateTreasury.Paid(address(p), id, "server", alice, 30e6);
        vm.expectEmit(address(p));
        emit ISpendingPolicy.Executed(id, "server");
        vm.prank(bob);
        p.execute(id);
        assertEq(uint8(p.getProposal(id).state), uint8(ISpendingPolicy.State.Executed));
        assertTrue(t.paid("server"));
        assertEq(t.available(), 70e6);
        assertEq(u.balanceOf(alice), 30e6);
        assertEq(s.totalSupply(), 300e6);
        vm.expectRevert();
        p.execute(id);
        uint256 duplicate = p.propose("server", bob, 1, "duplicate");
        p.approve(duplicate);
        vm.expectRevert();
        p.execute(duplicate);
        assertEq(t.available(), 70e6);
    }

    function testQuotaVoteDoesNotAuthorizePayment() public {
        SingleOwner policy = SingleOwner(address(t.spendingPolicy()));
        policy.transferOwnership(alice);
        vm.prank(alice);
        policy.acceptOwnership();
        u.mint(address(t), 100e6);
        vm.prank(alice);
        uint256 invoice = policy.propose("server", bob, 30e6, "cloud");

        vm.roll(block.number + 1);
        uint256 change =
            s.proposeChange(Corporate.Pool.Unallocated, Corporate.Pool.Rewards, 60e6, "PRs");
        assertEq(change, invoice);
        s.voteChange(change, true);
        vm.warp(block.timestamp + 2 days);
        s.executeChange(change);

        assertEq(s.remainingRewards(), 460e6);
        assertEq(s.unallocated(), 40e6);
        assertEq(t.available(), 100e6);
        vm.expectRevert();
        policy.execute(invoice);
        vm.expectRevert();
        policy.approve(invoice);

        vm.prank(alice);
        policy.approve(invoice);
        policy.execute(invoice);
        assertEq(t.available(), 70e6);
        assertEq(s.totalSupply(), 300e6);
        assertEq(s.availableQuota(Corporate.Pool.Funding), 200e6);
    }

    function testRetryAfterFunding() public {
        SingleOwner p = SingleOwner(address(t.spendingPolicy()));
        uint256 id = p.propose("server", alice, 30e6, "cloud");
        p.approve(id);
        u.mint(address(t), 100e6);
        // Another commitment takes effect between approval and execution.
        stdstore.target(address(t)).sig(t.committed.selector).checked_write(80e6);
        vm.expectRevert();
        p.execute(id);
        assertTrue(p.canExecute(id));
        assertFalse(t.paid("server"));
        assertEq(u.balanceOf(alice), 0);
        u.mint(address(t), 10e6);
        p.execute(id);
        assertEq(t.available(), 0);
        assertEq(u.balanceOf(address(t)), 80e6);
        assertEq(u.balanceOf(alice), 30e6);
    }

    function testPaymentRequiresActualReceipt() public {
        SingleOwner p = SingleOwner(address(t.spendingPolicy()));
        u.mint(address(t), 30e6);
        uint256 id = p.propose("server", alice, 30e6, "cloud");
        p.approve(id);
        vm.mockCall(address(u), abi.encodeCall(IERC20.transfer, (alice, 30e6)), abi.encode(true));
        vm.expectRevert();
        p.execute(id);
        assertTrue(p.canExecute(id));
        assertFalse(t.paid("server"));
        assertEq(t.available(), 30e6);
    }

    function testPolicyCannotSpendFromAnotherTreasury() public {
        vm.prank(alice);
        Corporate other = new Corporate(
            "jean/B",
            "B@jean",
            address(u),
            alice,
            Corporate.Plan(1000e6, 300e6, 400e6, 200e6, 100e6),
            ""
        );
        CorporateTreasury otherT = other.treasury();
        SingleOwner otherPolicy = SingleOwner(address(otherT.spendingPolicy()));
        assertEq(otherPolicy.owner(), alice);
        u.mint(address(otherT), 30e6);
        vm.prank(address(t.spendingPolicy()));
        vm.expectRevert();
        otherT.pay(1, "server", bob, 30e6);
        assertFalse(otherT.paid("server"));
        assertEq(otherT.available(), 30e6);
    }
}
