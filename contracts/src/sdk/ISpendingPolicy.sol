// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

interface ISpendingPolicy {
    enum State {
        None,
        Pending,
        Approved,
        Rejected,
        Cancelled,
        Executed
    }

    struct Proposal {
        bytes32 invoice;
        address to;
        uint256 amount;
        bytes32 purpose;
        address proposer;
        State state;
        uint256 readyAt;
    }

    event Proposed(
        uint256 indexed id,
        bytes32 indexed invoice,
        address indexed proposer,
        address to,
        uint256 amount,
        bytes32 purpose
    );
    event Decided(uint256 indexed id, State state, uint256 readyAt);
    event Executed(uint256 indexed id, bytes32 indexed invoice);

    function treasury() external view returns (address);
    function asset() external view returns (address);
    function propose(bytes32 invoice, address to, uint256 amount, bytes32 purpose)
        external
        returns (uint256);
    function getProposal(uint256 id) external view returns (Proposal memory);
    function cancel(uint256 id) external;

    /// Checks approval, timing and the active policy. Funds and invoice reuse are checked at payment.
    function canExecute(uint256 id) external view returns (bool);
    function execute(uint256 id) external;
}

interface ISpendingTreasury {
    function spendingPolicy() external view returns (ISpendingPolicy);
    function pay(uint256 id, bytes32 invoice, address to, uint256 amount) external;
}
