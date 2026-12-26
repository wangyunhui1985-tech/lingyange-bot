// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

/// @title LingyangeBatchFund
/// @notice Generic ERC-20 batch distributor. Callers approve this contract,
/// then pull tokens with transferFrom. No addresses are hardcoded.
/// Anubis DAI and FT are both ERC-20 tokens; this contract never sends native value.
interface IERC20TransferFrom {
    function transferFrom(address from, address to, uint256 amount) external returns (bool);
}

contract LingyangeBatchFund {
    error InvalidBatch();
    error TransferFailed(uint256 index);

    function batchTransferToken(address token, address[] calldata recipients, uint256[] calldata amounts) external {
        uint256 n = recipients.length;
        if (n == 0 || n != amounts.length) revert InvalidBatch();
        for (uint256 i; i < n; ++i) {
            _pull(token, recipients[i], amounts[i], i);
        }
    }

    function batchTransferSameToken(address token, address[] calldata recipients, uint256 amount) external {
        uint256 n = recipients.length;
        if (n == 0 || amount == 0) revert InvalidBatch();
        for (uint256 i; i < n; ++i) {
            _pull(token, recipients[i], amount, i);
        }
    }

    function _pull(address token, address recipient, uint256 amount, uint256 index) private {
        if (recipient == address(0) || amount == 0) revert InvalidBatch();
        (bool ok, bytes memory data) = token.call(
            abi.encodeWithSelector(IERC20TransferFrom.transferFrom.selector, msg.sender, recipient, amount)
        );
        if (!ok || (data.length != 0 && !abi.decode(data, (bool)))) revert TransferFailed(index);
    }
}
