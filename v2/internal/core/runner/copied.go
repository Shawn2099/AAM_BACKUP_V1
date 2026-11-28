package runner

import (
	"os"
	"path/filepath"
	"sync"

	"aam/internal/rclone"
)

// copiedFile is the copied.txt evidence of one transfer (spec 07 s6.8.3): UTF-8, one path per
// line for each "Copied" line rclone reports. It is also the rclone.Request.Handler of the transfer
// step, so it is created empty before the transfer and may stay empty.
type copiedFile struct {
	mu  sync.Mutex
	f   *os.File
	err error
}

// CopiedFileName is the name of the copied-paths list in a run folder.
const CopiedFileName = "copied.txt"

// newCopiedFile creates (truncates) copied.txt in runDir.
func newCopiedFile(runDir string) (*copiedFile, error) {
	f, err := os.Create(filepath.Join(runDir, CopiedFileName))
	if err != nil {
		return nil, err
	}
	return &copiedFile{f: f}, nil
}

// Copied appends one path and a newline. A write error is kept and reported by Close.
func (c *copiedFile) Copied(path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return
	}
	if _, err := c.f.WriteString(path + "\n"); err != nil {
		c.err = err
	}
}

// Progress is not recorded in copied.txt.
func (c *copiedFile) Progress(rclone.Progress) {}

// Close closes the file and returns the first write or close error.
func (c *copiedFile) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	cerr := c.f.Close()
	if c.err != nil {
		return c.err
	}
	return cerr
}

var _ rclone.Handler = (*copiedFile)(nil)
