// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {Checkpoints} from "@openzeppelin/contracts/utils/structs/Checkpoints.sol";
import {SafeCast} from "@openzeppelin/contracts/utils/math/SafeCast.sol";
import {GovernedInventory} from "../community/GovernedInventory.sol";

contract Cooperative is GovernedInventory {
    using Checkpoints for Checkpoints.Trace208;
    mapping(address => Checkpoints.Trace208) private members;

    event MembershipChanged(address indexed account, bool admitted);

    constructor(address admin, IERC20 currency)
        GovernedInventory("Cooperative", "COOP", admin, currency)
    {
        _changeMember(admin, true);
        remainingRewards = 5_000_000e6;
        reserves[Pool.Development] = 2_000_000e6;
        reserves[Pool.Partnership] = 1_000_000e6;
        reserves[Pool.Maintenance] = 500_000e6;
        _mint(admin, 1_500_000e6);
        _mint(address(this), 8_500_000e6);
    }

    function votesAt(address account, uint48 height) public view override returns (uint256) {
        require(height < block.number);
        return members[account].upperLookupRecent(height);
    }

    function proposeMembership(address account, bool admit) external returns (uint256) {
        require((members[account].latest() == 0) == admit);
        return
            _propose(admit ? Action.Admit : Action.Remove, account, 0, Pool.Development, address(0));
    }

    function _changeMember(address account, bool admit) internal override {
        require((members[account].latest() == 0) == admit);
        uint208 count = electorate.latest();
        require(admit || count > 1);
        uint48 height = SafeCast.toUint48(block.number);
        members[account].push(height, admit ? 1 : 0);
        electorate.push(height, admit ? count + 1 : count - 1);
        emit MembershipChanged(account, admit);
    }
}
