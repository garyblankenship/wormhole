package types

import "errors"

// ErrStreamToolArgumentsLimit reports that a provider stream exceeded the
// cumulative tool-call argument budget. Use errors.Is to identify this failure.
var ErrStreamToolArgumentsLimit = errors.New("stream tool arguments exceed 10 MiB limit")

// ErrStreamToolCallsLimit reports excessive call count or retained tool metadata.
var ErrStreamToolCallsLimit = errors.New("stream tool call limit exceeded")
