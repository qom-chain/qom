// SPDX-License-Identifier: LGPL-3.0-only
pragma solidity >=0.8.17;

/// @dev Address: 0x0000000000000000000000000000000000000402
interface IPqauth {
    event Registered(address indexed account, bytes pubKey);
    event WindowOpened(address indexed account, uint64 expiryHeight);
    event Rotated(address indexed account, bytes newPubKey);
    /// @dev Emitted after WindowOpened when a window is opened with caps.
    event WindowCapsSet(
        address indexed account,
        uint64 maxTxCount,
        uint256 maxValue,
        uint256 maxValuePerTx,
        address[] allowedTargets
    );
    /// @dev Emitted when closeEVMWindow closes an open window.
    event WindowClosed(address indexed account, uint64 closedAtHeight);

    function register(bytes calldata pubKey, bytes calldata popSignature) external;
    function registerAndOpenWindow(bytes calldata pubKey, bytes calldata popSignature) external;
    function rotate(
        bytes calldata newPubKey,
        bytes calldata oldSignature,
        bytes calldata newSignature
    ) external;
    /// @dev Uncapped (time-only) window. Unchanged; clears any caps.
    function openEVMWindow(bytes calldata signature) external;
    /// @dev Window with caps signed by the ML-DSA-87 key.
    /// maxTxCount >= 1 (type(uint64).max = no limit).
    /// maxValue / maxValuePerTx: native spend in the base denom, counted as
    /// value + gasLimit * maxFeePerGas per tx (type(uint256).max = no limit).
    /// allowedTargets (Safe mode): at most 8, strictly ascending, no zero
    /// address. It restricts CONTRACT targets only (accounts with code,
    /// precompiles, contract creation is refused). Plain transfers to accounts
    /// without code are allowed to any address within the count/value caps.
    /// Empty = any contract. Under a value cap a precompile is reachable only
    /// if it is listed. Signed under domain qomx-mldsa-open-evm-window-capped-v2.
    function openEVMWindowCapped(
        bytes calldata signature,
        uint64 maxTxCount,
        uint256 maxValue,
        uint256 maxValuePerTx,
        address[] calldata allowedTargets
    ) external;
    /// @dev Session window: openEVMWindowCapped with a caller-chosen length in
    /// blocks (1..100000) instead of the module's evm_window_duration. Needs a
    /// real tx-count or total-value cap. Signed under domain
    /// qomx-mldsa-open-evm-window-session-v1 (duration is in the payload).
    function openEVMWindowSession(
        bytes calldata signature,
        uint64 duration,
        uint64 maxTxCount,
        uint256 maxValue,
        uint256 maxValuePerTx,
        address[] calldata allowedTargets
    ) external;
    /// @dev Close the caller's window now (ML-DSA-87 signed).
    function closeEVMWindow(bytes calldata signature) external;

    function isRegistered(address account) external view returns (bool);
    function pubkey(address account) external view returns (bytes memory);
    function windowOpenUntil(address account) external view returns (uint64);
    function windowCaps(address account)
        external
        view
        returns (
            bool open,
            bool capped,
            uint64 expiryHeight,
            uint64 txRemaining,
            uint256 valueRemaining,
            uint256 maxValuePerTx,
            address[] memory allowedTargets
        );
    function params() external view returns (uint64 windowDuration, bool restrictCosmosPrecompiles);
}
