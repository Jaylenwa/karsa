package permission

import (
	"fmt"
	"log/slog"

	"github.com/jaylen/karsa/internal/pathguard"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

type workspaceBoundary struct{}

func newWorkspaceBoundary() workspaceBoundary {
	return workspaceBoundary{}
}

func (b workspaceBoundary) Evaluate(profile types.PermissionProfile, req EvaluateRequest, spec tools.ToolPermissionSpec) *Decision {
	if profile == types.PermissionProfileFullAccess || req.Context == nil || scopeEmpty(req.Context.Scope) {
		return nil
	}
	access := &pathguard.PathAccess{
		Scope:      req.Context.Scope,
		WorkingDir: req.WorkingDir,
	}
	reason := ""
	if spec.Class == tools.PermissionClassShell {
		result := pathguard.CheckBashScopeBoundaryForAccess(spec.ShellCommand, req.Context.Scope, req.WorkingDir, shellBoundaryAccessMode(spec.ShellCommand))
		if result.Status == pathguard.BashBoundaryOutside {
			reason = result.Reason
		}
	} else {
		for _, ref := range spec.Paths {
			if ref.Path == "" {
				continue
			}
			if !pathAllowedForToolClass(ref.Path, access, spec.Class) {
				switch ref.Kind {
				case tools.PermissionPathSearch:
					reason = fmt.Sprintf("%s searches path outside permission scope: %s", req.Tool.Name(), ref.Path)
				default:
					reason = fmt.Sprintf("%s targets path outside permission scope: %s", req.Tool.Name(), ref.Path)
				}
				break
			}
		}
	}
	if reason == "" {
		return nil
	}
	slog.Info("permission: scope boundary requires approval", "tool", req.Tool.Name(), "reason", reason, "scope", req.Context.Scope, "workingDir", req.WorkingDir)
	return ask(reason, string(sourceWorkspaceBoundary), b.route(profile))
}

func (b workspaceBoundary) route(profile types.PermissionProfile) types.ApprovalRoute {
	return newModePolicy().ApprovalRoute(profile, sourceWorkspaceBoundary)
}

func pathAllowedForToolClass(path string, access *pathguard.PathAccess, class tools.PermissionClass) bool {
	switch class {
	case tools.PermissionClassReadOnly:
		return pathguard.IsPathInReadableScope(path, access)
	case tools.PermissionClassBuiltinFileWrite, tools.PermissionClassBuiltinFileEdit, tools.PermissionClassBuiltinFileDelete:
		return pathguard.IsPathInWritableScope(path, access)
	default:
		return pathguard.IsPathInReadableScope(path, access)
	}
}

func scopeEmpty(scope types.PermissionScope) bool {
	return len(scope.WorkspaceRoots) == 0 &&
		len(scope.ScratchRoots) == 0 &&
		len(scope.AssetRoots) == 0 &&
		len(scope.ExplicitReadRoots) == 0
}

func shellBoundaryAccessMode(command string) pathguard.BashScopeAccessMode {
	if ClassifyShellMutation(command) == ShellReadOnly {
		return pathguard.BashScopeReadable
	}
	return pathguard.BashScopeWritable
}
