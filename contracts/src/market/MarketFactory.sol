// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;

import {IERC20Metadata} from "@openzeppelin/contracts/token/ERC20/extensions/IERC20Metadata.sol";
import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";

interface IListingMandate {
    function canList(address factory, uint256 number, address executor) external view returns (bool);
}

contract MarketFactory is Ownable {
    IERC20Metadata public immutable quote;

    enum State {
        None,
        Pending,
        Rejected,
        Listed
    }

    struct Request {
        uint256 number;
        address applicant;
        State state;
    }

    mapping(address => Request) public requests;
    mapping(address => bool) public bindOnApproval;
    mapping(address => bool) public byMandate;

    event Applied(address indexed share, uint256 indexed number, address applicant);
    event Rejected(address indexed share, uint256 indexed number, bytes32 reason);

    constructor(IERC20Metadata currency, address reviewer) Ownable(reviewer) {
        require(currency.decimals() == 6);
        quote = currency;
    }

    function applyForListing(address share) external {
        address applicant = Ownable(share).owner();
        require(msg.sender == applicant || msg.sender == share);
        _apply(share, applicant, false);
    }

    function applyByMandate(address share) external {
        require(msg.sender != share);
        _apply(share, msg.sender, true);
    }

    function _apply(address share, address applicant, bool mandate) private {
        Request storage request = requests[share];
        require(request.state == State.None || request.state == State.Rejected);
        require(share != address(quote) && applicant != address(0) && applicant != owner());
        uint256 number = request.number + 1;
        if (mandate) {
            require(IListingMandate(share).canList(address(this), number, applicant));
        }
        IERC20Metadata token = IERC20Metadata(share);
        require(token.totalSupply() > 0 && token.decimals() == 6);

        requests[share] = Request(number, applicant, State.Pending);
        byMandate[share] = mandate;
        bindOnApproval[share] = msg.sender == share;
        emit Applied(share, number, applicant);
    }

    function reject(address share, uint256 number, bytes32 reason) external onlyOwner {
        Request storage request = requests[share];
        require(request.state == State.Pending && request.number == number && reason != 0);
        request.state = State.Rejected;
        emit Rejected(share, number, reason);
    }
}
