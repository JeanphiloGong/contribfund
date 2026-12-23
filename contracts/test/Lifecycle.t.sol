// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {Test} from "forge-std/Test.sol";
import {ERC20} from "@openzeppelin/contracts/token/ERC20/ERC20.sol";
import {ContribShare} from "../src/ContribShare.sol";
import {ProjectTreasury} from "../src/ProjectTreasury.sol";

contract Asset is ERC20 {
    constructor() ERC20("Test Asset", "U") {}

    function decimals() public pure override returns (uint8) {
        return 6;
    }

    function mint(address to, uint256 amount) external {
        _mint(to, amount);
    }
}

contract LifecycleTest is Test {
    Asset internal u;
    ContribShare internal s;
    ProjectTreasury internal t;
    address internal alice = address(0xA);
    address internal bob = address(0xB);
    uint256 internal constant UNIT = 1e6;

    function setUp() public {
        u = new Asset();
        s = new ContribShare("jean/CF-Lab", "CFLAB", address(u), address(this));
        t = s.treasury();
    }

    function testEmptyProject() public {
        assertEq(s.name(), "jean/CF-Lab");
        assertEq(s.symbol(), "CFLAB");
        assertEq(s.decimals(), 6);
        assertEq(s.owner(), address(this));
        assertEq(t.owner(), address(this));
        assertTrue(address(t) != address(s) && address(t).code.length > 0);
        assertEq(address(s.settlementToken()), address(u));
        assertEq(address(t.asset()), address(u));
        assertEq(address(t.share()), address(s));
        assertEq(s.totalSupply(), 0);
        assertEq(s.balanceOf(address(t)), 0);
        assertEq(u.balanceOf(address(t)), 0);
        vm.expectRevert(ContribShare.InvalidInput.selector);
        new ContribShare("bad", "BAD", address(0), alice);
    }

    function testRejectDirectDeposits() public {
        vm.expectRevert(ContribShare.InvalidInput.selector);
        s.transfer(address(s), 1);
        vm.expectRevert(ContribShare.InvalidInput.selector);
        s.transfer(address(t), 1);
    }
}
