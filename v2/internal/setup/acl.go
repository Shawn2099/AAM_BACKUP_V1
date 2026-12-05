package setup

import (
	"context"
	"path/filepath"

	"aam/internal/winsys"
)

// Owner step details in the upgrade report (#55).
const (
	RootOwnerNoteSet    = "Administrators made the owner of the data folder"
	RootOwnerNoteFailed = "Setup could not make Administrators the owner of the data folder. Backups still work. An administrator can run this command: icacls <data folder> /setowner *S-1-5-32-544 /T /C"
)

// ApplyRootACL applies the Root directory ACL: SYSTEM (the service) and Administrators only, then makes
// Administrators the owner (#55). A failed owner step never fails it (P197); applyRootACL returns that step.
func ApplyRootACL(ctx context.Context, w WinOps, root string) error {
	_, _, err := applyRootACL(ctx, w, root)
	return err
}

// applyRootACL applies the grants (an error fails the caller), then the owner step, returned as a report step
// with warned true when it failed.
func applyRootACL(ctx context.Context, w WinOps, root string) (owner StepResult, warned bool, err error) {
	if err := w.ApplyACL(ctx, winsys.ACLRootArgv(root)); err != nil {
		return StepResult{}, false, err
	}
	const name = "root_owner"
	if err := w.ApplyACL(ctx, [][]string{winsys.ACLRootOwnerArgv(root)}); err != nil {
		return StepResult{Name: name, State: "warning", Detail: RootOwnerNoteFailed + ": " + err.Error()}, true, nil
	}
	return StepResult{Name: name, State: "done", Detail: RootOwnerNoteSet}, false, nil
}

// ApplyParentACL lets SYSTEM create folders in source's parent directory. The grant is not inherited by
// subfolders (STATUS I6).
func ApplyParentACL(ctx context.Context, w WinOps, sourcePath string) error {
	parent := filepath.Dir(filepath.Clean(sourcePath))
	if parent == "" || parent == "." || parent == sourcePath {
		return nil
	}
	return w.ApplyACL(ctx, [][]string{winsys.ACLSourceParentArgv(parent)})
}
