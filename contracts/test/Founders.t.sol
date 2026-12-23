// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {LifecycleTest} from "./Lifecycle.t.sol";
import {ContribShare} from "../src/ContribShare.sol";

contract FoundersTest is LifecycleTest {
    function testFounders() public {
        vm.expectRevert(ContribShare.InvalidInput.selector);
        s.issueFounders();

        s.configure(ContribShare.Plan(1000e6, alice, 300e6, 400e6, 200e6, 100e6));
        vm.prank(alice);
        vm.expectRevert(abi.encodeWithSelector(Ownable.OwnableUnauthorizedAccount.selector, alice));
        s.issueFounders();
        assertFalse(s.initialized());
        assertEq(s.remainingFounder(), 300e6);
        assertEq(s.totalSupply(), 0);

        vm.expectEmit(true, true, false, true, address(s));
        emit IERC20.Transfer(address(0), alice, 300e6);
        s.issueFounders();
        assertTrue(s.initialized());
        assertEq(s.remainingFounder(), 0);
        assertEq(s.remainingRewards(), 400e6);
        assertEq(s.remainingFunding(), 200e6);
        assertEq(s.unallocated(), 100e6);
        assertEq(u.balanceOf(address(t)), 0);

        vm.expectRevert(ContribShare.InvalidInput.selector);
        s.issueFounders();
        assertEq(s.balanceOf(alice), 300e6);
        assertEq(s.totalSupply(), 300e6);
        assertEq(s.cumulativeIssued(), 300e6);
    }

    function testDefaultPlanKeepsFounderAfterHandover() public {
        s.configure(
            ContribShare.Plan(
                10_000_000e6, alice, 3_000_000e6, 1_000_000e6, 1_000_000e6, 5_000_000e6
            )
        );
        s.transferOwnership(bob);
        vm.prank(bob);
        s.acceptOwnership();

        vm.expectRevert(
            abi.encodeWithSelector(Ownable.OwnableUnauthorizedAccount.selector, address(this))
        );
        s.issueFounders();
        vm.prank(bob);
        s.issueFounders();

        assertEq(s.balanceOf(alice), 3_000_000e6);
        assertEq(s.balanceOf(bob), 0);
        assertEq(s.totalSupply(), 3_000_000e6);
        assertEq(s.cumulativeIssued(), 3_000_000e6);
        assertEq(s.remainingFounder(), 0);
        assertEq(
            s.cumulativeIssued() + s.remainingRewards() + s.remainingFunding() + s.unallocated(),
            s.maxSupply()
        );
    }
}
