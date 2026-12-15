package types

// GHSA-qcm4-6mc8-8gwc (cosmos/evm v0.6.6 / v0.7.5) fix activation.
//
// Below the activation height the legacy v1.1.0 behaviour is kept so historical
// blocks replay identically. At and above it:
//   - precompiles/common runNativeAction charges the native action's gas on
//     every exit path, including errors;
//   - x/vm/statedb shares the precompile call counter between a top-level
//     StateDB and every StateDB nested in its precompile calls.
//
// It uses the same activation height as hardening v3 (H3): one constant,
// MainnetHardeningV3ActivationHeight, or the devnet override
// hardeningV3ActivationHeightValue. There is no separate qcm4 build flag.
var qcm4FixActivationHeight = hardeningV3ActivationHeight

// Qcm4FixActivationHeight returns the effective qcm4 activation height.
func Qcm4FixActivationHeight() int64 { return qcm4FixActivationHeight }

// Qcm4FixActive reports whether the GHSA-qcm4 fix applies at height.
func Qcm4FixActive(height int64) bool { return height >= qcm4FixActivationHeight }

// SetQcm4FixActivationHeightForTesting overrides the activation height. Tests only.
func SetQcm4FixActivationHeightForTesting(height int64) (restore func()) {
	prev := qcm4FixActivationHeight
	qcm4FixActivationHeight = height
	return func() { qcm4FixActivationHeight = prev }
}
