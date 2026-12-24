// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {Test} from "forge-std/Test.sol";
import {ERC20} from "@openzeppelin/contracts/token/ERC20/ERC20.sol";
import {SampleAccess} from "./SourceAccess.t.sol";
import {ISubscription} from "../src/sdk/ISubscription.sol";
import {ILifetime} from "../src/sdk/ILifetime.sol";

contract AccessCoin is ERC20 {
    constructor() ERC20("Lab USD", "U") {}

    function decimals() public pure override returns (uint8) {
        return 6;
    }

    function mint(address user, uint256 n) external {
        _mint(user, n);
    }
}

contract TermsTest is Test {
    function testSubscriptionAndLifetimeQuotes() public {
        ISubscription subscription = ISubscription(address(11_111));
        ILifetime lifetime = ILifetime(address(22_222));
        AccessCoin coin = new AccessCoin();
        address treasury = address(33_333);
        address[2] memory policies = [address(subscription), address(lifetime)];
        for (uint256 i = 0; i < policies.length; i++) {
            vm.mockCall(policies[i], abi.encodeWithSignature("paymentToken()"), abi.encode(coin));
            vm.mockCall(policies[i], abi.encodeWithSignature("treasury()"), abi.encode(treasury));
            vm.mockCall(policies[i], abi.encodeWithSignature("price()"), abi.encode(uint256(1e6)));
        }
        vm.mockCall(
            address(subscription),
            abi.encodeWithSignature("duration()"),
            abi.encode(uint256(30 days))
        );

        assertEq(subscription.paymentToken(), address(coin));
        assertEq(lifetime.paymentToken(), address(coin));
        assertEq(subscription.treasury(), treasury);
        assertEq(lifetime.treasury(), treasury);
        assertEq(subscription.price(), 1e6);
        assertEq(lifetime.price(), 1e6);
        assertEq(subscription.duration(), 30 days);
    }

    function testPurchaseCallsUseDifferentSignatures(bytes32 order) public pure {
        bytes memory renewal = abi.encodeCall(ISubscription.subscribe, (order));
        bytes memory purchase = abi.encodeCall(ILifetime.purchase, (order));
        assertEq(renewal, abi.encodeWithSignature("subscribe(bytes32)", order));
        assertEq(purchase, abi.encodeWithSignature("purchase(bytes32)", order));
        assertNotEq(renewal, purchase);
    }

    function testReadOnlyPolicyHasNoQuote() public {
        SampleAccess policy = new SampleAccess(address(this));
        assertTrue(policy.hasAccess(address(this)));
        vm.expectRevert();
        ILifetime(address(policy)).price();
    }
}
