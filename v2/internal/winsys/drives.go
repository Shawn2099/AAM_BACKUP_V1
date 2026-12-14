package winsys

// Drive is one drive letter of this PC, for the dashboard's folder browser (2.1 U2, B4).
type Drive struct {
	Root string // "C:\"
	Kind string // "fixed" (the browser lists fixed drives only, B4)
}
