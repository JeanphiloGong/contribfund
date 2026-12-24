// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

interface ISourceAccess {
    function hasAccess(address account) external view returns (bool);
}
