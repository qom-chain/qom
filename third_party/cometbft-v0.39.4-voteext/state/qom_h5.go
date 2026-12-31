package state

// QOMHardeningV5Active is wired by the QOM app to its H5 activation check.
// When nil (e.g. standalone CometBFT unit tests), legacy pre-H5 BFT Time
// behavior is preserved so existing tests and historical replay stay identical.
var QOMHardeningV5Active func(height int64) bool

func qomH5Active(height int64) bool {
	return QOMHardeningV5Active != nil && QOMHardeningV5Active(height)
}
