// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";
import {ERC20} from "@openzeppelin/contracts/token/ERC20/ERC20.sol";
import {LifecycleTest} from "./Lifecycle.t.sol";
import {Corporate} from "../src/templates/corporate/Corporate.sol";
import {IListingMandate, MarketFactory} from "../src/market/MarketFactory.sol";

// The council account models execution of a governance decision.
contract CommunityShare is ERC20, IListingMandate {
    address private immutable council;
    address private factory;
    uint256 private number;
    address private executor;

    constructor() ERC20("Community", "COM") {
        council = msg.sender;
        _mint(msg.sender, 100e6);
    }

    function decimals() public pure override returns (uint8) {
        return 6;
    }

    function decide(address target, uint256 requestNumber, address who) external {
        require(msg.sender == council);
        factory = target;
        number = requestNumber;
        executor = who;
    }

    function canList(address target, uint256 requestNumber, address who)
        external
        view
        returns (bool)
    {
        return target == factory && requestNumber == number && who == executor;
    }
}

contract ApplyTest is LifecycleTest {
    function testNoSupply() public {
        MarketFactory factory = new MarketFactory(u, bob);
        vm.expectRevert();
        factory.applyForListing(address(s));
        (uint256 number,, MarketFactory.State state) = factory.requests(address(s));
        assertEq(number, 0);
        assertEq(uint8(state), uint8(MarketFactory.State.None));
    }

    function testReapply() public {
        MarketFactory factory = new MarketFactory(u, bob);
        address share = address(s);
        s.configure(Corporate.Plan(1000e6, alice, 300e6, 400e6, 200e6, 100e6));
        s.issueFounders();
        vm.prank(alice);
        vm.expectRevert();
        factory.applyForListing(share);

        vm.expectEmit(address(factory));
        emit MarketFactory.Applied(share, 1, address(this));
        factory.applyForListing(share);
        assertFalse(factory.byMandate(share));
        assertFalse(factory.bindOnApproval(share));
        vm.expectRevert();
        factory.applyForListing(share);
        vm.expectRevert(
            abi.encodeWithSelector(Ownable.OwnableUnauthorizedAccount.selector, address(this))
        );
        factory.reject(share, 1, "audit");

        vm.startPrank(bob);
        vm.expectRevert();
        factory.reject(share, 1, bytes32(0));
        vm.expectEmit(address(factory));
        emit MarketFactory.Rejected(share, 1, "audit");
        factory.reject(share, 1, "audit");
        vm.stopPrank();
        (,, MarketFactory.State rejected) = factory.requests(share);
        assertEq(uint8(rejected), uint8(MarketFactory.State.Rejected));

        factory.applyForListing(share);
        vm.prank(bob);
        vm.expectRevert();
        factory.reject(share, 1, "old");
        (uint256 number, address applicant, MarketFactory.State state) = factory.requests(share);
        assertEq(number, 2);
        assertEq(applicant, address(this));
        assertEq(uint8(state), uint8(MarketFactory.State.Pending));
        assertEq(s.balanceOf(alice), 300e6);
    }

    function testMandate() public {
        MarketFactory factory = new MarketFactory(u, bob);
        CommunityShare project = new CommunityShare();
        address share = address(project);
        project.decide(address(0xF), 1, alice);
        vm.prank(alice);
        vm.expectRevert();
        factory.applyByMandate(share);
        project.decide(address(factory), 1, alice);
        vm.expectRevert();
        factory.applyByMandate(share);
        vm.prank(alice);
        factory.applyByMandate(share);
        assertTrue(factory.byMandate(share));
        assertFalse(factory.bindOnApproval(share));

        vm.prank(bob);
        factory.reject(share, 1, "review");
        vm.prank(alice);
        vm.expectRevert();
        factory.applyByMandate(share);
        project.decide(address(factory), 2, alice);
        vm.prank(alice);
        factory.applyByMandate(share);
        (uint256 number, address applicant, MarketFactory.State state) = factory.requests(share);
        assertEq(number, 2);
        assertEq(applicant, alice);
        assertEq(uint8(state), uint8(MarketFactory.State.Pending));
    }

    function testReviewerCannotApplyWithMandate() public {
        MarketFactory factory = new MarketFactory(u, bob);
        CommunityShare project = new CommunityShare();
        project.decide(address(factory), 1, bob);
        vm.prank(bob);
        vm.expectRevert();
        factory.applyByMandate(address(project));
    }

    function testProjectBindingOnlyAppliesToCurrentRequest() public {
        MarketFactory factory = new MarketFactory(u, bob);
        s.configure(Corporate.Plan(1000e6, address(this), 300e6, 400e6, 200e6, 100e6));
        s.issueFounders();
        vm.prank(address(s));
        factory.applyForListing(address(s));
        assertTrue(factory.bindOnApproval(address(s)));
        (, address applicant,) = factory.requests(address(s));
        assertEq(applicant, s.owner());
        vm.prank(bob);
        factory.reject(address(s), 1, "review");
        factory.applyForListing(address(s));
        assertFalse(factory.bindOnApproval(address(s)));
    }
}
