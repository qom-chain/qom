package pqauth

const (
	// Method names as declared in the ABI.
	RegisterMethod              = "register"
	RegisterAndOpenWindowMethod = "registerAndOpenWindow"
	RotateMethod                = "rotate"
	OpenEVMWindowMethod         = "openEVMWindow"
	IsRegisteredMethod          = "isRegistered"
	PubkeyMethod                = "pubkey"
	WindowOpenUntilMethod       = "windowOpenUntil"
	ParamsMethod                = "params"
	OpenEVMWindowCappedMethod   = "openEVMWindowCapped"
	OpenEVMWindowSessionMethod  = "openEVMWindowSession"
	CloseEVMWindowMethod        = "closeEVMWindow"
	WindowCapsMethod            = "windowCaps"

	EventRegistered   = "Registered"
	EventWindowOpened = "WindowOpened"
	EventRotated      = "Rotated"
	EventWindowCaps   = "WindowCapsSet"
	EventWindowClosed = "WindowClosed"
)
