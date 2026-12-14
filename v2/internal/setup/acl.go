package setup

import (
	"context"
	"path/filepath"
	"time"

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
//
// When SYSTEM may already create folders there (the usual case: a drive root or a folder with the Windows
// default ACL), nothing is changed. This matters: icacls re-applies inheritance to every child object even for
// a grant that is not inherited, so on a large drive root it ran for minutes and hit the time limit (fresh
// install on the trial box, 2026-12-14: E:\ with several big trees, about 5.5 minutes). When the grant is
// needed, it gets a long limit (parentACLLimit) and a timeout names itself.
func ApplyParentACL(ctx context.Context, w WinOps, sourcePath string) error {
	parent := filepath.Dir(filepath.Clean(sourcePath))
	if parent == "" || parent == "." || parent == sourcePath {
		return nil
	}
	argvs := [][]string{winsys.ACLSourceParentArgv(parent)}
	pw, ok := w.(parentACLWin)
	if !ok {
		return w.ApplyACL(ctx, argvs)
	}
	if can, err := pw.SystemCanCreateFolders(parent); err == nil && can {
		return nil
	}
	return pw.ApplyACLLimit(ctx, argvs, parentACLLimit)
}

// parentACLLimit is the time limit of the source-parent grant when it is needed.
const parentACLLimit = 30 * time.Minute

// parentACLWin is the part of WinOps that ApplyParentACL uses when it is there (RealWin has it; older test
// fakes do not, and then the grant runs as before).
type parentACLWin interface {
	SystemCanCreateFolders(path string) (bool, error)
	ApplyACLLimit(ctx context.Context, argvs [][]string, limit time.Duration) error
}
