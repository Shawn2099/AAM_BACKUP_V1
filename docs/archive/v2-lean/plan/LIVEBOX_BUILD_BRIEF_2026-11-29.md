# Livebox Go harness: shared brief for chunk agents (2026-11-29)

Spec: docs/v2-lean/plan/LIVEBOX_GO_TESTMATRIX_2026-11-29.md (sections 1, 2 mapping, 4 chunks) and LIVEBOX_GO_PORT_PLAN_2026-11-29.md. Python source to port (read only): C:\Users\malliath\Desktop\aam_rclone\tools\livebox\.

Rules
- Worktree C:\Users\malliath\Desktop\aam_rclone_go, Go module in v2/. Work ONLY on your assigned file(s) under v2/internal/livebox/. Never edit product code, other chunks' files, or types.go (use `Check` and the verdict consts from it).
- Every file starts with `//go:build livebox`, package `livebox`.
- Disk on this PC is nearly full (~1 GB). Only run `go vet -tags livebox ./internal/livebox/` from v2/ (and `go build` of that package). NEVER `go test ./...` or build other packages. Do not run go test at all unless your task says so.
- Real code, no placeholders or TODO stubs. Standard library plus existing aam/internal packages only. Other agents are writing sibling files at the same time; if a sibling type you need is not there yet, define only what you need in your own file with a name prefixed by your chunk (e.g. calDay) ONLY if the matrix does not name it; otherwise use the matrix name and tell me in your report.
- Do not commit. Report: files written, exported API (signatures), and any spec ambiguity you resolved.
