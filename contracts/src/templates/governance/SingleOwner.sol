// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {ContribSpendingPolicy} from "../../sdk/ContribSpendingPolicy.sol";

contract SingleOwner is ContribSpendingPolicy {
    constructor(address target, address currency, address finance)
        ContribSpendingPolicy(target, currency, finance)
    {}

    function approve(uint256 id) external onlyOwner {
        _decide(id, State.Approved, block.timestamp);
    }

    function reject(uint256 id) external onlyOwner {
        _decide(id, State.Rejected, 0);
    }
}
