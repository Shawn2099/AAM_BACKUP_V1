package web

// GET /settings/folder (2.1 U2, B4): the folder browser. The dashboard allows no script, so it is plain pages: the
// drives of this PC, then the folders of one folder, each name a link one level deeper. "Use This Folder" is a GET
// form to /settings that only fills the source field of the page; the normal Save and its validation still decide
// (nothing is saved here).
//
// Safety (plan risk 19): admin with a fresh login only (the route gate), folder names only (never files or their
// sizes), local drive paths only (X:\...), no "..", no UNC, no relative path.

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"

	"aam/internal/winsys"
)

// folderMax is the most folder names one page lists.
const folderMax = 1000

// Test seams: the drive list and the folder read.
var (
	listDrives = winsys.Drives
	readFolder = os.ReadDir
)

var errFolderPath = errors.New("the folder must be a full path on a drive of the main server, such as D:\\Data")

// cleanFolderPath checks a path the browser was asked for and returns it in the form "X:\a\b" (no trailing
// backslash except for a drive root). UNC and device paths, relative paths, "..", a bare drive letter and
// characters a folder name cannot hold are refused.
func cleanFolderPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if len(p) < 3 || p[1] != ':' || (p[2] != '\\' && p[2] != '/') {
		return "", errFolderPath
	}
	if l := p[0] | 0x20; l < 'a' || l > 'z' {
		return "", errFolderPath
	}
	var parts []string
	for _, seg := range strings.FieldsFunc(p[3:], func(r rune) bool { return r == '\\' || r == '/' }) {
		if seg == ".." || seg == "." || strings.ContainsAny(seg, ":*?\"<>|\x00") || strings.ContainsAny(seg, "\x01\x02\x03\x04\x05\x06\x07\x08\t\n\r") {
			return "", errFolderPath
		}
		parts = append(parts, seg)
	}
	root := strings.ToUpper(p[:1]) + `:\`
	return root + strings.Join(parts, `\`), nil
}

// parentFolder is the folder above clean, or "" for a drive root (which means the drive list).
func parentFolder(clean string) string {
	i := strings.LastIndex(clean, `\`)
	if i <= 2 {
		return ""
	}
	return clean[:i]
}

type folderEntry struct {
	Name string
	Href string
	Use  string
}

type folderPage struct {
	layoutData
	Drives    []folderDrive
	Here      string // "" for the drive list
	UpHref    string
	Folders   []folderEntry
	Truncated bool
	Problem   string
}

type folderDrive struct {
	Root, Kind, Href string
}

func folderHref(p string) string { return "/settings/folder?p=" + url.QueryEscape(p) }

func folderPageHandler(d ServerDeps) http.Handler {
	log := logOf(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := folderPage{layoutData: layoutFor(r.Context(), "Choose A Folder")}
		status := http.StatusOK
		raw := r.URL.Query().Get("p")
		if raw == "" {
			drives, err := listDrives()
			if err != nil {
				log.Warn("folder_drives", "err", err.Error())
				page.Problem = "AAM Backup could not list the drives of the main server."
			}
			for _, dr := range drives {
				page.Drives = append(page.Drives, folderDrive{Root: dr.Root, Kind: dr.Kind, Href: folderHref(dr.Root)})
			}
		} else {
			clean, err := cleanFolderPath(raw)
			if err != nil {
				writeMessage(w, message{Code: http.StatusBadRequest, Title: "AAM Backup did not accept the folder",
					Lines: []string{"AAM Backup cannot open that folder. Choose a full path on a drive of the main server, such as D:\\Data."}, LinkHref: "/settings/folder", LinkText: "Back To Drives"})
				return
			}
			page.Here = clean
			page.UpHref = "/settings/folder"
			if up := parentFolder(clean); up != "" {
				page.UpHref = folderHref(up)
			}
			entries, err := readFolder(clean)
			if err != nil {
				log.Info("folder_read", "err", err.Error())
				page.Problem = "AAM Backup cannot open this folder. The folder can be missing, or AAM Backup has no access to it."
				status = http.StatusOK
			}
			for _, e := range entries {
				name := e.Name()
				if !e.IsDir() || strings.HasPrefix(name, "$") || strings.EqualFold(name, "System Volume Information") {
					continue
				}
				child := strings.TrimRight(clean, `\`) + `\` + name
				page.Folders = append(page.Folders, folderEntry{Name: name, Href: folderHref(child), Use: child})
			}
			sort.Slice(page.Folders, func(i, j int) bool {
				return strings.ToLower(page.Folders[i].Name) < strings.ToLower(page.Folders[j].Name)
			})
			if len(page.Folders) > folderMax {
				page.Folders, page.Truncated = page.Folders[:folderMax], true
			}
		}
		body, err := renderPage("folder", page)
		if err != nil {
			log.Error("render", "page", "folder", "err", err.Error())
			writeMessage(w, programErrorMessage())
			return
		}
		writeHTMLPage(w, status, body)
	})
}

// chosenFolder is the folder of GET /settings?use_source=...: the checked path when it is a folder that exists,
// else a plain sentence for the page.
func chosenFolder(raw string) (path, problem string) {
	clean, err := cleanFolderPath(raw)
	if err != nil {
		return "", "AAM Backup did not use the folder. Choose a full path on a drive of the main server, such as D:\\Data."
	}
	if st, err := os.Stat(clean); err != nil || !st.IsDir() {
		return "", "AAM Backup did not use the folder: " + clean + " does not exist now."
	}
	return clean, ""
}
