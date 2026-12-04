package types

// OperationUsage sums reported token counts across a tool run. Calls includes
// every model-handler invocation, even when it fails or reports no usage.
type OperationUsage struct {
	Reported       *Usage `json:"reported,omitempty"`
	Calls          int    `json:"calls"`
	CallsWithUsage int    `json:"calls_with_usage"`
}

// Clone returns a detached snapshot of the operation totals.
func (u *OperationUsage) Clone() *OperationUsage {
	if u == nil {
		return nil
	}
	copy := *u
	copy.Reported = CloneUsage(u.Reported)
	return &copy
}

// ToolRunError preserves the counts observed before a tool run failed.
type ToolRunError struct {
	OperationUsage *OperationUsage
	Err            error
}

func (e *ToolRunError) Error() string { return e.Err.Error() }
func (e *ToolRunError) Unwrap() error { return e.Err }
