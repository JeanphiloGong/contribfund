// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";
import {LifecycleTest} from "./Lifecycle.t.sol";
import {Corporate} from "../src/templates/corporate/Corporate.sol";
import {CorporateTreasury} from "../src/templates/corporate/CorporateTreasury.sol";

contract IsolationTest is LifecycleTest {
    function testIsolation() public {
        Corporate other = new Corporate("jean/B", "BBB", address(u), alice);
        CorporateTreasury otherT = other.treasury();
        assertNotEq(address(otherT), address(t));
        assertEq(address(otherT.share()), address(other));
        assertEq(address(otherT.asset()), address(t.asset()));

        u.mint(address(otherT), 8 * UNIT);
        assertEq(u.balanceOf(address(otherT)), 8 * UNIT);
        assertEq(u.balanceOf(address(t)), 0);
        assertEq(s.totalSupply(), 0);
        assertEq(other.totalSupply(), 0);

        vm.prank(alice);
        otherT.transferOwnership(bob);
        assertEq(otherT.owner(), alice);
        assertEq(otherT.pendingOwner(), bob);
        vm.expectRevert(
            abi.encodeWithSelector(Ownable.OwnableUnauthorizedAccount.selector, address(this))
        );
        otherT.acceptOwnership();

        vm.prank(bob);
        otherT.acceptOwnership();
        assertEq(otherT.owner(), bob);
        assertEq(otherT.pendingOwner(), address(0));
        assertEq(other.owner(), alice);
        assertEq(t.owner(), address(this));
        assertEq(s.owner(), address(this));
    }
}
