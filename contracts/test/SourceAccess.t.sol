// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {Test} from "forge-std/Test.sol";
import {ISourceAccess} from "../src/sdk/ISourceAccess.sol";

contract SampleAccess is ISourceAccess {
    address private immutable READER;

    constructor(address account) {
        READER = account;
    }

    function hasAccess(address account) external view override returns (bool) {
        return account != address(0) && account == READER;
    }
}

contract SourceAccessTest is Test {
    function testAccessIsScopedToAccountAndProject() public {
        address alice = address(0xA);
        address bob = address(0xB);
        ISourceAccess p = new SampleAccess(alice);
        ISourceAccess q = new SampleAccess(bob);

        assertTrue(p.hasAccess(alice));
        assertFalse(q.hasAccess(alice));
        assertTrue(q.hasAccess(bob));
        assertFalse(p.hasAccess(bob));
        assertFalse(p.hasAccess(address(0)));
    }

    function testAddressWithoutPolicyCannotProveAccess() public view {
        ISourceAccess missing = ISourceAccess(address(0x123456));
        (bool ok, bytes memory data) =
            address(missing).staticcall(abi.encodeCall(ISourceAccess.hasAccess, (address(0xA))));
        assertTrue(ok);
        assertEq(data.length, 0);
    }
}
