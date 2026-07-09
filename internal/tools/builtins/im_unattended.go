package builtins

import "github.com/jaylen/karsa/internal/tools"

const imUnattendedToolError = "This tool is unavailable for IM-driven runs because phone control cannot wait for desktop interaction."

func isIMDrivenRun(opts *tools.CallOptions) bool {
	if opts == nil || opts.Context == nil {
		return false
	}
	value, _ := opts.Context["originIM"].(bool)
	return value
}
