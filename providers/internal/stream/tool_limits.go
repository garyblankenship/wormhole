package stream

// MaxToolArgumentsBytes bounds argument fragments retained across all calls in a stream.
const MaxToolArgumentsBytes = 10 << 20

// Bound the metadata retained while calls are assembled, even with no arguments.
const (
	MaxToolCalls         = 1024
	MaxToolMetadataBytes = 10 << 20
)
