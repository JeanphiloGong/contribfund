// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {Votes} from "@openzeppelin/contracts/governance/utils/Votes.sol";
import {EIP712} from "@openzeppelin/contracts/utils/cryptography/EIP712.sol";
import {Checkpoints} from "@openzeppelin/contracts/utils/structs/Checkpoints.sol";
import {SafeCast} from "@openzeppelin/contracts/utils/math/SafeCast.sol";
import {GovernedInventory} from "../community/GovernedInventory.sol";

contract DAO is GovernedInventory, Votes {
    using Checkpoints for Checkpoints.Trace208;

    constructor(address admin, IERC20 currency)
        GovernedInventory("Community DAO", "DAO", admin, currency)
        EIP712("Community DAO", "1")
    {
        remainingRewards = 3_000_000e6;
        reserves[Pool.Development] = 5_000_000e6;
        _mint(admin, 2_000_000e6);
        _mint(address(this), 8_000_000e6);
    }

    function _getVotingUnits(address account) internal view override returns (uint256) {
        return balanceOf(account);
    }

    function votesAt(address account, uint48 height) public view override returns (uint256) {
        return getPastVotes(account, height);
    }

    function _update(address from, address to, uint256 amount) internal override {
        super._update(from, to, amount);
        _transferVotingUnits(from, to, amount);
        if (from == address(0) || from == address(this)) {
            electorate.push(
                SafeCast.toUint48(block.number),
                SafeCast.toUint208(totalSupply() - balanceOf(address(this)))
            );
        }
    }
}
