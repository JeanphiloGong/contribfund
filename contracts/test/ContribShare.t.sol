// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {Test} from "forge-std/Test.sol";
import {ERC20} from "@openzeppelin/contracts/token/ERC20/ERC20.sol";
import {ContribShare} from "../src/ContribShare.sol";

contract MockTUSD8 is ERC20 {
    bool private transfersBlocked;

    constructor() ERC20("Mock tUSD8", "tUSD8") {}

    function blockTransfers() external {
        transfersBlocked = true;
    }

    function _update(address from, address to, uint256 value) internal override {
        require(!transfersBlocked, "test payout blocked");
        super._update(from, to, value);
    }

    function decimals() public pure override returns (uint8) {
        return 6;
    }

    function mint(address recipient, uint256 amount) external {
        _mint(recipient, amount);
    }
}

contract ContribShareTest is Test {
    uint256 private constant ONE = 1e6;

    address private owner;
    address private deployer;
    address private alice;
    MockTUSD8 private token;
    ContribShare private share;

    function setUp() public {
        owner = makeAddr("owner");
        deployer = makeAddr("deployer");
        alice = makeAddr("alice");
        token = new MockTUSD8();

        vm.prank(deployer);
        share = new ContribShare("jean/contribfund", "CFUND", address(token), owner);

        token.mint(owner, 2 * ONE);
    }

    function _depositAndIssue() private {
        vm.startPrank(owner);
        token.approve(address(share), 2 * ONE);
        share.deposit(2 * ONE);
        share.issueForContribution(keccak256("pr-1"), alice, ONE);
        vm.stopPrank();
    }

    function testDepositIssueAndPartialRedeem() public {
        _depositAndIssue();

        vm.prank(alice);
        share.redeem(400_000);

        assertEq(share.balanceOf(alice), 600_000);
        assertEq(token.balanceOf(alice), 400_000);
        assertEq(share.reserve(), 1_600_000);
    }

    function testIssueRejectsUnbackedShares() public {
        _depositAndIssue();
        vm.expectRevert(ContribShare.InsufficientReserve.selector);
        vm.prank(owner);
        share.issueForContribution(keccak256("pr-2"), alice, 2 * ONE);

        assertEq(share.balanceOf(alice), ONE);
        assertEq(share.reserve(), 2 * ONE);
    }

    function testPayoutRevertRestoresBurnedShares() public {
        _depositAndIssue();
        token.blockTransfers();

        vm.expectRevert(abi.encodeWithSignature("Error(string)", "test payout blocked"));
        vm.prank(alice);
        share.redeem(400_000);

        assertEq(share.balanceOf(alice), ONE);
        assertEq(token.balanceOf(alice), 0);
        assertEq(share.reserve(), 2 * ONE);
    }

    function testRedeemRequiresEnoughShares() public {
        _depositAndIssue();
        vm.expectRevert(abi.encodeWithSignature(
            "ERC20InsufficientBalance(address,uint256,uint256)", alice, ONE, 2 * ONE
        ));
        vm.prank(alice);
        share.redeem(2 * ONE);
        assertEq(share.balanceOf(alice), ONE);
    }

    function testOnlyOwnerCanDepositAndIssue() public {
        assertEq(share.owner(), owner);

        vm.expectRevert(abi.encodeWithSignature("OwnableUnauthorizedAccount(address)", deployer));
        vm.prank(deployer);
        share.issueForContribution(keccak256("pr-1"), alice, ONE);

        vm.expectRevert(abi.encodeWithSignature("OwnableUnauthorizedAccount(address)", deployer));
        vm.prank(deployer);
        share.deposit(ONE);

        vm.prank(alice);
        vm.expectRevert();
        share.issueForContribution(keccak256("pr-1"), alice, ONE);

        vm.prank(alice);
        vm.expectRevert();
        share.deposit(ONE);
    }

    function testContributionCannotBeIssuedTwice() public {
        _depositAndIssue();

        vm.expectRevert(ContribShare.ContributionAlreadyIssued.selector);
        vm.prank(owner);
        share.issueForContribution(keccak256("pr-1"), alice, ONE);
    }

    function testInitializationIsOptionalAndOneTime() public {
        assertEq(share.totalSupply(), 0);

        vm.startPrank(owner);
        token.approve(address(share), 2 * ONE);
        share.deposit(2 * ONE);
        share.initializeShares(owner, 400_000);
        share.issueForContribution(keccak256("pr-1"), alice, 1_600_000);
        vm.expectRevert(ContribShare.IssuanceAlreadyStarted.selector);
        share.initializeShares(owner, 1);
        vm.stopPrank();

        assertEq(share.balanceOf(owner), 400_000);
        assertEq(share.balanceOf(alice), 1_600_000);
    }

    function testZeroAmountsAreRejected() public {
        vm.prank(owner);
        vm.expectRevert(ContribShare.ZeroAmount.selector);
        share.deposit(0);

        vm.prank(owner);
        vm.expectRevert(ContribShare.ZeroAmount.selector);
        share.issueForContribution(keccak256("pr-1"), alice, 0);

        vm.prank(owner);
        vm.expectRevert(ContribShare.ZeroContributionId.selector);
        share.issueForContribution(bytes32(0), alice, ONE);

        vm.prank(alice);
        vm.expectRevert(ContribShare.ZeroAmount.selector);
        share.redeem(0);
    }
}
