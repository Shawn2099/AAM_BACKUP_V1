// Package diskfree is a test-only fake for the free-space surface (runner.Deps.DiskFree, nas.Deps.DiskFree).
// The production default is the real Windows call, so a test that builds those deps without setting
// DiskFree would depend on the developer's C: drive (AAM-SYS-05 floor 1 GiB). Tests set Fake so the
// result is independent of the machine. Tests that deliberately exercise the floor set their own function.
package diskfree

// Bytes is the free space Fake reports: far above the 1 GiB floor on every machine.
const Bytes = int64(100) << 30

// Fake reports Bytes free on every path and no error.
func Fake(string) (int64, error) { return Bytes, nil }
