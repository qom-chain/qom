package state

// QOMXABCIVoteExtensionRoundPatched is true when this CometBFT tree injects
// vote.Round and vote.Type into in-process ABCI ExtendVote and
// VerifyVoteExtension requests. evmd refuses to start unless this const is
// present, so a build against stock v0.39.4 will not compile the guard.
const QOMXABCIVoteExtensionRoundPatched = true
