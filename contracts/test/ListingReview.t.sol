// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {Test} from "forge-std/Test.sol";
import {Asset} from "@corporate/test/Lifecycle.t.sol";
import {CommunityShare} from "./Apply.t.sol";
import {MarketFactory} from "../src/market/MarketFactory.sol";
import {SpotBook} from "../src/market/SpotBook.sol";
import {GovernedInventory} from "@community/GovernedInventory.sol";
import {Corporate} from "@corporate/src/Corporate.sol";
import {Cooperative} from "@cooperative/Cooperative.sol";
import {DAO} from "@dao/DAO.sol";

contract ListingReviewTest is Test {
    Asset currency;
    MarketFactory factory;
    address constant REVIEWER = address(0xB);
    address constant EXECUTOR = address(0xA);

    function setUp() public {
        currency = new Asset();
        factory = new MarketFactory(currency, REVIEWER);
    }

    function testCorporateRequestBecomesStaleAfterOwnershipTransfer() public {
        Corporate project = new Corporate(
            "jean/CF-Lab",
            "CFLAB",
            address(currency),
            address(this),
            Corporate.Plan(1000e6, 300e6, 400e6, 200e6, 100e6),
            ""
        );
        address share = address(project);
        factory.applyForListing(share);
        (uint256 number, address applicant,) = factory.requests(share);
        assertFalse(factory.byMandate(share));
        assertEq(applicant, project.owner());

        project.transferOwnership(EXECUTOR);
        assertEq(applicant, project.owner());
        vm.prank(EXECUTOR);
        project.acceptOwnership();
        assertNotEq(applicant, project.owner());
        reject(share, number, "owner-changed");
    }

    function testTemplateEvidence() public {
        bytes32 salt = keccak256("coop");
        bytes memory init =
            abi.encodePacked(type(Cooperative).creationCode, abi.encode(address(this), currency));
        address expected = vm.computeCreate2Address(salt, keccak256(init), address(this));
        Cooperative project = new Cooperative{salt: salt}(address(this), currency);
        assertEq(address(project), expected);
        checkInventory(project, 5_000_000e6);

        CommunityShare custom = new CommunityShare();
        assertEq(custom.decimals(), project.decimals());
        bytes32 original = address(project).codehash;
        assertNotEq(address(custom).codehash, original);

        // V3 accepts a direct submission. The reviewer must check its route and current authority.
        factory.applyForListing(address(project));
        project.transferOwnership(EXECUTOR);
        vm.prank(EXECUTOR);
        project.acceptOwnership();
        assertEq(address(project).codehash, original);
        assertEq(project.owner(), EXECUTOR);
        (, address applicant,) = factory.requests(address(project));
        assertNotEq(applicant, project.owner());
        rejectDirectRequest(project);
    }

    function testDAOOwnerCannotSubstituteForMandate() public {
        bytes32 salt = keccak256("dao");
        bytes memory init =
            abi.encodePacked(type(DAO).creationCode, abi.encode(address(this), currency));
        address expected = vm.computeCreate2Address(salt, keccak256(init), address(this));
        DAO project = new DAO{salt: salt}(address(this), currency);
        assertEq(address(project), expected);
        checkInventory(project, 3_000_000e6);
        factory.applyForListing(address(project));
        assertEq(project.owner(), address(this));
        rejectDirectRequest(project);

        project.delegate(address(this));
        checkMandate(project, 2);
    }

    function testCooperativeMandateRevokedDuringReview() public {
        Cooperative project = new Cooperative(address(this), currency);
        checkMandate(project, 1);
    }

    function checkInventory(GovernedInventory project, uint256 rewards) private view {
        assertEq(address(project.treasury().share()), address(project));
        assertEq(address(project.treasury().asset()), address(currency));
        assertEq(project.treasury().owner(), address(project));
        assertEq(project.owner(), address(this));
        assertEq(project.totalSupply(), 10_000_000e6);
        assertEq(project.remainingRewards(), rewards);
        assertEq(project.decimals(), 6);
    }

    function rejectDirectRequest(GovernedInventory project) private {
        address share = address(project);
        (uint256 number, address applicant, MarketFactory.State state) = factory.requests(share);
        assertEq(uint8(state), uint8(MarketFactory.State.Pending));
        assertFalse(factory.byMandate(share));
        assertFalse(project.canList(address(factory), number, applicant));
        reject(share, number, "mandate-required");
    }

    function checkMandate(GovernedInventory project, uint256 number) private {
        vm.roll(block.number + 1);
        decide(project, number, EXECUTOR);
        address share = address(project);
        vm.prank(EXECUTOR);
        factory.applyByMandate(share);
        (uint256 id, address applicant, MarketFactory.State state) = factory.requests(share);
        assertEq(id, number);
        assertEq(applicant, EXECUTOR);
        assertEq(uint8(state), uint8(MarketFactory.State.Pending));
        assertTrue(factory.byMandate(share));
        assertTrue(project.canList(address(factory), id, applicant));

        decide(project, id, address(0));
        assertTrue(factory.byMandate(share));
        assertFalse(project.canList(address(factory), id, applicant));
        reject(share, id, "mandate-revoked");
    }

    function decide(GovernedInventory project, uint256 number, address executor) private {
        uint256 proposal = project.proposeListing(address(factory), number, executor);
        project.vote(proposal, true);
        vm.warp(block.timestamp + 2 days);
        project.execute(proposal);
    }

    function reject(address share, uint256 number, bytes32 reason) private {
        vm.expectEmit(address(factory));
        emit MarketFactory.Rejected(share, number, reason);
        vm.prank(REVIEWER);
        factory.reject(share, number, reason);
        (,, MarketFactory.State state) = factory.requests(share);
        assertEq(uint8(state), uint8(MarketFactory.State.Rejected));
    }

    function testCustomShareSettlementAndRefundLeaveApplicationPending() public {
        CommunityShare project = new CommunityShare();
        project.decide(address(factory), 1, EXECUTOR);
        vm.prank(EXECUTOR);
        factory.applyByMandate(address(project));

        // Exercise an isolated book without approving the application.
        SpotBook book = new SpotBook(project, currency, address(this));
        book.setOpen(true);
        uint256 expiry = block.timestamp + 60;
        project.approve(address(book), 10e6);
        uint256 ask = book.place(false, 10, 3e6, expiry, 0);
        currency.mint(EXECUTOR, 16e6);
        vm.startPrank(EXECUTOR);
        currency.approve(address(book), 16e6);
        uint256 bid = book.place(true, 4, 4e6, expiry, 0);
        vm.stopPrank();
        book.matchOrders(bid, ask);
        assertEq(project.balanceOf(address(book)), 6e6);
        assertEq(project.balanceOf(EXECUTOR), 4e6);
        assertEq(currency.balanceOf(address(this)), 12e6);
        assertEq(currency.balanceOf(EXECUTOR), 4e6);

        book.setOpen(false);
        vm.prank(EXECUTOR);
        vm.expectRevert();
        book.cancel(ask);
        assertEq(project.balanceOf(address(book)), 6e6);
        book.cancel(ask);
        assertEq(project.balanceOf(address(this)), 96e6);
        assertEq(project.balanceOf(address(book)), 0);
        assertEq(currency.balanceOf(address(book)), 0);
        (,, MarketFactory.State state) = factory.requests(address(project));
        assertEq(uint8(state), uint8(MarketFactory.State.Pending));
    }
}
