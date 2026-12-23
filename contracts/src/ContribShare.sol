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

    function _update(address from, address to, uint256 amount) internal override {
        if (to == address(this) || (to == address(treasury) && msg.sender != address(treasury))) {
            revert InvalidInput();
        }
        super._update(from, to, amount);
    }
}
