package setup

import (
	"context"
	"path/filepath"

	"aam/internal/winsys"
)

// ApplyRootACL applies the Root directory ACL: SYSTEM (the service) and Administrators only.
func ApplyRootACL(ctx context.Context, w WinOps, root string) error {
	return w.ApplyACL(ctx, winsys.ACLRootArgv(root))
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
