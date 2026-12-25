// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {IERC20Errors} from "@openzeppelin/contracts/interfaces/draft-IERC6093.sol";
import {LifecycleTest} from "./Lifecycle.t.sol";
import {CorporateTreasury} from "../src/templates/corporate/CorporateTreasury.sol";

contract IncomeTest is LifecycleTest {
    function testReceipts() public {
        u.mint(alice, 80e6);
        u.mint(bob, 20e6);

        vm.startPrank(alice);
        u.approve(address(t), 80e6);
        vm.expectEmit(address(t));
        emit CorporateTreasury.Received(alice, CorporateTreasury.Source.Operations, 80e6);
        t.receiveIncome(CorporateTreasury.Source.Operations, 80e6);
        vm.stopPrank();
        assertEq(t.available(), 80e6);

        vm.startPrank(bob);
        u.approve(address(t), 20e6);
        vm.expectEmit(address(t));
        emit CorporateTreasury.Received(bob, CorporateTreasury.Source.Sponsorship, 20e6);
        t.receiveIncome(CorporateTreasury.Source.Sponsorship, 20e6);
        vm.stopPrank();

        assertEq(u.balanceOf(alice), 0);
        assertEq(u.balanceOf(bob), 0);
        assertEq(t.available(), 100e6);
        assertEq(s.totalSupply(), 300e6);
    }

    function testRequiresPayerApproval() public {
        u.mint(alice, 80e6);
        vm.prank(alice);
        vm.expectRevert(
            abi.encodeWithSelector(
                IERC20Errors.ERC20InsufficientAllowance.selector, address(t), 0, 80e6
            )
        );
        t.receiveIncome(CorporateTreasury.Source.Operations, 80e6);
        assertEq(u.balanceOf(alice), 80e6);
        assertEq(t.available(), 0);
    }

    function testRejectsZeroAmount() public {
        vm.expectRevert();
        t.receiveIncome(CorporateTreasury.Source.Sponsorship, 0);
    }

    function testRejectsTransferWithoutReceipt() public {
        u.mint(address(this), 20e6);
        u.approve(address(t), 20e6);
        vm.mockCall(
            address(u),
            abi.encodeCall(IERC20.transferFrom, (address(this), address(t), 20e6)),
            abi.encode(true)
        );
        vm.expectRevert();
        t.receiveIncome(CorporateTreasury.Source.Sponsorship, 20e6);
        assertEq(t.available(), 0);
    }
}
