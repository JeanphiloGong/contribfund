// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {Test} from "forge-std/Test.sol";
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {Asset} from "./Lifecycle.t.sol";
import {Corporate} from "../src/templates/corporate/Corporate.sol";

contract ShortAsset is Asset {
    function _update(address from, address to, uint256 value) internal override {
        // Mint the full test balance, but deliver one unit less on positive transfers.
        super._update(from, to, from == address(0) || value == 0 ? value : value - 1);
    }
}

contract ShortPayTest is Test {
    function testShortPaymentRevertsSubscription() public {
        ShortAsset token = new ShortAsset();
        Corporate project = new Corporate(
            "jean/lab",
            "lab@jean",
            address(token),
            address(this),
            Corporate.Plan(1000e6, 300e6, 400e6, 200e6, 100e6),
            ""
        );
        address treasury = address(project.treasury());
        address investor = address(0xB);

        vm.roll(block.number + 1);
        uint256 id = project.proposeRound(100e6, 2e6, block.timestamp + 2 days + 60);
        project.voteChange(id, true);
        vm.warp(block.timestamp + 2 days);
        project.executeChange(id);

        token.mint(investor, 100e6);
        vm.startPrank(investor);
        token.approve(address(project), 100e6);
        vm.expectCall(
            address(token), abi.encodeCall(IERC20.transferFrom, (investor, treasury, 100e6))
        );
        vm.expectRevert(Corporate.InvalidInput.selector);
        project.subscribe(1, 50e6, 100e6, block.timestamp + 60);
        vm.stopPrank();

        assertEq(token.balanceOf(treasury), 0);
        assertEq(token.balanceOf(investor), 100e6);
        assertEq(token.allowance(investor, address(project)), 100e6);
        assertEq(project.roundLeft(), 100e6);
        assertEq(project.remainingFunding(), 200e6);
        assertEq(project.totalSupply(), 300e6);
        assertEq(project.cumulativeIssued(), 300e6);
        assertEq(project.balanceOf(investor), 0);
    }
}
