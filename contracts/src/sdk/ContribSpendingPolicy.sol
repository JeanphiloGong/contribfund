// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";
import {Ownable2Step} from "@openzeppelin/contracts/access/Ownable2Step.sol";
import {ISpendingPolicy, ISpendingTreasury} from "./ISpendingPolicy.sol";

abstract contract ContribSpendingPolicy is ISpendingPolicy, Ownable2Step {
    address public immutable override treasury;
    address public immutable override asset;
    uint256 public count;
    mapping(uint256 => Proposal) private requests;

    constructor(address target, address currency, address author) Ownable(author) {
        require(target != address(0) && currency != address(0));
        treasury = target;
        asset = currency;
    }

    function propose(bytes32 invoice, address to, uint256 amount, bytes32 purpose)
        public
        virtual
        override
        onlyOwner
        returns (uint256 id)
    {
        require(invoice != 0 && to != address(0) && to != treasury && amount > 0 && purpose != 0);
        id = ++count;
        requests[id] = Proposal(invoice, to, amount, purpose, msg.sender, State.Pending, 0);
        emit Proposed(id, invoice, msg.sender, to, amount, purpose);
    }

    function getProposal(uint256 id) public view override returns (Proposal memory) {
        return requests[id];
    }

    function _decide(uint256 id, State state, uint256 readyAt) internal {
        Proposal storage p = requests[id];
        require(p.state == State.Pending);
        require(state == State.Approved || state == State.Rejected || state == State.Cancelled);
        p.state = state;
        p.readyAt = readyAt;
        emit Decided(id, state, readyAt);
    }

    function cancel(uint256 id) external override onlyOwner {
        _decide(id, State.Cancelled, 0);
    }

    function canExecute(uint256 id) public view override returns (bool) {
        Proposal storage p = requests[id];
        return p.state == State.Approved && block.timestamp >= p.readyAt
            && address(ISpendingTreasury(treasury).spendingPolicy()) == address(this);
    }

    function execute(uint256 id) external override {
        require(canExecute(id));
        Proposal storage p = requests[id];
        p.state = State.Executed;
        ISpendingTreasury(treasury).pay(id, p.invoice, p.to, p.amount);
        emit Executed(id, p.invoice);
    }
}
