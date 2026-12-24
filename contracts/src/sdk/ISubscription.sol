// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {ISourceAccess} from "./ISourceAccess.sol";

interface ISubscription is ISourceAccess {
    /// @dev amount is in payment token units. until is a Unix timestamp or zero for lifetime access.
    event Paid(bytes32 indexed order, address indexed buyer, uint256 amount, uint256 until);

    function paymentToken() external view returns (address);
    function treasury() external view returns (address);
    function price() external view returns (uint256);
    /// @return The subscription period in seconds.
    function duration() external view returns (uint256);
    function expiresAt(address buyer) external view returns (uint256);

    function subscribe(bytes32 order) external;
}
