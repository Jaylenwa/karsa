package builtins

import (
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/tools/filestate"
)

func recordFileWrite(opts *tools.CallOptions, filePath string) (string, error) {
	if state, ok := filestate.FromContext(opts.Context); ok {
		return state.RecordWrite(filePath, true)
	}
	return filestate.FileHash(filePath)
}
