package setup

import (
	"context"
	"path/filepath"

	"aam/internal/winsys"
)

// ApplyRootACL applies the Root directory ACL for the service identity.
func ApplyRootACL(ctx context.Context, w WinOps, root, serviceAccount string) error {
	sid, err := w.AccountSID(serviceAccount)
	if err != nil {
		return err
	}
	return w.ApplyACL(ctx, winsys.ACLRootArgv(root, sid))
}

// ApplyParentACL grants folder creation rights on source's parent directory.
func ApplyParentACL(ctx context.Context, w WinOps, sourcePath, serviceAccount string) error {
	parent := filepath.Dir(filepath.Clean(sourcePath))
	if parent == "" || parent == "." || parent == sourcePath {
		return nil
	}
	sid, err := w.AccountSID(serviceAccount)
	if err != nil {
		return err
	}
	return w.ApplyACL(ctx, [][]string{winsys.ACLSourceParentArgv(parent, sid)})
}
