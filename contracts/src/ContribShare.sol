// SPDX-License-Identifier: MIT
// requires the contract to be compiled with Solidity version `0.8.24`
pragma solidity 0.8.24

// imports OpenZeppelin's `ERC20` implementation so we can provide standard ERC-20 token behavior
import {ERC20} from "@openzeppelin/contracts/token/ERC20/ERC20.sol";

// imports the `IERC20` interface, which describes the standard ERC-20 functions and events expected from a token contract
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";

// imports OpenZeppelin's `SafeERC20` library, which provides safer wrappers around ERC-20 operations, particularyly for tokens whose functions do not return values consistently
import {SafeERC20} from "@openzeppelin/contracts/token/ERC20/utils/SafeERC20.sol";

// imports OpenZeppelin's ownership module. It provides an owner account and access-control utilities, commonly including an `onlyOwner` modifier.
import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";


// declares `ContribShare` contract and makes it inherit from both `ERC20` and `Ownable`
contract ContribShare is ERC20, Ownable {
    // makes `SafeERC20` library functions available as methods on values of type `IERC20` within the contract
    using SafeERC20 for IERC20;

    // declares a custom error that later code can use to signal a zero-address condition
    error ZeroAddress();

    // declares a no-argument custom error for a zero amount condition.
    error ZeroAmount();

    // declares a no-argument error for a zero contribution identifire.
    error ZeroContributionID();

    // declares an error that can distinguish an operation attempted after issuance has started
    error IssuanceAlreadyStarted();

    // declares an error for an insufficient-reserve condition
    error InsufficientReserve();

    // declares the settlement-token reference as contract state
    IERC20 public immutable settlementToken;
    // declares a public lookup table that associates each contribution identifier with an issuance flag.
    mapping(bytes32 contributionId => bool issued) public contributionIssued;
    // declares a publicly readable Boolean flag for whether issuance has started
    bool public issuanceStarted;
}
