// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {IERC20} from "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";
import {Ownable2Step} from "@openzeppelin/contracts/access/Ownable2Step.sol";
import {ERC20} from "@openzeppelin/contracts/token/ERC20/ERC20.sol";
import {ProjectTreasury} from "./ProjectTreasury.sol";

contract ContribShare is ERC20, Ownable2Step {
    error InvalidInput();
    ProjectTreasury public immutable treasury;
    IERC20 public immutable settlementToken;

    struct Plan {
        uint256 cap;
        address founder;
        uint256 initial;
        uint256 incentive;
        uint256 funding;
        uint256 unallocated;
    }

    uint256 public maxSupply;
    uint256 public cumulativeIssued;
    address public founder;
    bool public initialized;
    uint256 public remainingFounder;
    uint256 public remainingRewards;
    uint256 public remainingFunding;
    uint256 public unallocated;

    event Configured(address indexed founder, uint256 cap);

    constructor(string memory name_, string memory symbol_, address asset, address admin)
        ERC20(name_, symbol_)
        Ownable(admin)
    {
        if (asset.code.length == 0) revert InvalidInput();
        settlementToken = IERC20(asset);
        treasury = new ProjectTreasury(settlementToken, admin);
    }

    function decimals() public pure override returns (uint8) {
        return 6;
    }

    function validatePlan(Plan calldata p) public view {
        if (p.founder == address(0) || p.founder == address(this) || p.founder == address(treasury))
        {
            revert InvalidInput();
        }
        if (
            p.cap > type(uint208).max || p.initial == 0 || p.incentive == 0
                || p.initial + p.incentive + p.funding + p.unallocated != p.cap
        ) {
            revert InvalidInput();
        }
    }

    function configure(Plan calldata p) external onlyOwner {
        if (maxSupply != 0) revert InvalidInput();
        validatePlan(p);

        maxSupply = p.cap;
        founder = p.founder;
        remainingFounder = p.initial;
        remainingRewards = p.incentive;
        remainingFunding = p.funding;
        unallocated = p.unallocated;
        emit Configured(p.founder, p.cap);
    }

    function issueFounders() external onlyOwner {
        uint256 amount = remainingFounder;
        if (initialized || amount == 0) revert InvalidInput();

        remainingFounder = 0;
        initialized = true;
        _issue(founder, amount);
    }

    function _issue(address to, uint256 amount) private {
        if (amount == 0 || cumulativeIssued + amount > maxSupply) revert InvalidInput();
        cumulativeIssued += amount;
        _mint(to, amount);
    }

    function _update(address from, address to, uint256 amount) internal override {
        if (to == address(this) || (to == address(treasury) && msg.sender != address(treasury))) {
            revert InvalidInput();
        }
        super._update(from, to, amount);
    }
}
