// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {ERC20} from "@openzeppelin/contracts/token/ERC20/ERC20.sol";
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {SafeERC20} from "@openzeppelin/contracts/token/ERC20/utils/SafeERC20.sol";
import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";

contract ContribShare is ERC20, Ownable {
    using SafeERC20 for IERC20;

    error ZeroAddress();
    error ZeroAmount();
    error ZeroContributionId();
    error IssuanceAlreadyStarted();
    error ContributionAlreadyIssued();
    error InsufficientReserve();

    IERC20 public immutable settlementToken;
    mapping(bytes32 contributionId => bool issued) public contributionIssued;
    bool public issuanceStarted;

    event TreasuryDeposited(address indexed from, uint256 amount);
    event SharesIssued(address indexed recipient, uint256 amount);
    event ContributionSharesIssued(
        bytes32 indexed contributionId, address indexed recipient, uint256 amount
    );
    event ProjectShareRedeemed(
        address indexed account, uint256 shareAmount, uint256 settlementAmount
    );

    constructor(
        string memory name_,
        string memory symbol_,
        address settlementToken_,
        address initialOwner
    ) ERC20(name_, symbol_) Ownable(initialOwner) {
        if (settlementToken_ == address(0)) {
            revert ZeroAddress();
        }
        settlementToken = IERC20(settlementToken_);
    }

    function decimals() public pure override returns (uint8) {
        return 6;
    }

    function deposit(uint256 amount) external onlyOwner {
        if (amount == 0) {
            revert ZeroAmount();
        }
        settlementToken.safeTransferFrom(msg.sender, address(this), amount);
        emit TreasuryDeposited(msg.sender, amount);
    }

    function initializeShares(address recipient, uint256 amount) external onlyOwner {
        if (issuanceStarted) {
            revert IssuanceAlreadyStarted();
        }
        _issue(recipient, amount);
        emit SharesIssued(recipient, amount);
    }

    function issueForContribution(bytes32 contributionId, address recipient, uint256 amount)
        external
        onlyOwner
    {
        if (contributionId == bytes32(0)) {
            revert ZeroContributionId();
        }
        if (contributionIssued[contributionId]) {
            revert ContributionAlreadyIssued();
        }
        contributionIssued[contributionId] = true;
        _issue(recipient, amount);
        emit ContributionSharesIssued(contributionId, recipient, amount);
    }

    function _issue(address recipient, uint256 amount) private {
        if (recipient == address(0)) {
            revert ZeroAddress();
        }
        if (amount == 0) {
            revert ZeroAmount();
        }
        if (totalSupply() + amount > reserve()) {
            revert InsufficientReserve();
        }
        issuanceStarted = true;
        _mint(recipient, amount);
    }

    function redeem(uint256 shareAmount) external {
        if (shareAmount == 0) {
            revert ZeroAmount();
        }
        if (shareAmount > reserve()) {
            revert InsufficientReserve();
        }
        _burn(msg.sender, shareAmount);
        settlementToken.safeTransfer(msg.sender, shareAmount);
        emit ProjectShareRedeemed(msg.sender, shareAmount, shareAmount);
    }

    function reserve() public view returns (uint256) {
        return settlementToken.balanceOf(address(this));
    }
}
