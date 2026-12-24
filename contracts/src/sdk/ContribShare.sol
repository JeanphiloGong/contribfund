// SPDX-License-Identifier: MIT
pragma solidity 0.8.24;
import {ERC20} from "@openzeppelin/contracts/token/ERC20/ERC20.sol";
import {Ownable} from "@openzeppelin/contracts/access/Ownable.sol";
import {Ownable2Step} from "@openzeppelin/contracts/access/Ownable2Step.sol";

abstract contract ContribShare is ERC20, Ownable2Step {
    uint8 private immutable _shareDecimals;

    constructor(string memory label, string memory ticker, uint8 precision, address admin)
        ERC20(label, ticker)
        Ownable(admin)
    {
        _shareDecimals = precision;
    }

    function decimals() public view override returns (uint8) {
        return _shareDecimals;
    }
}
