//go:build sim

package office

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"path"
	"strings"
)

// genBytes returns size deterministic bytes for key under the lane seed, with a small header that
// matches the file kind (so the files look like what they are named).
func genBytes(seed int64, key string, size int64) []byte {
	if size < 0 {
		size = 0
	}
	b := make([]byte, size)
	fillBytes(seed, key, b)
	hdr := header(key)
	copy(b, hdr)
	return b
}

func fillBytes(seed int64, key string, b []byte) {
	var s [32]byte
	h := sha256.New()
	_ = binary.Write(h, binary.LittleEndian, seed)
	h.Write([]byte(key))
	copy(s[:], h.Sum(nil))
	c := rand.NewChaCha8(s)
	_, _ = c.Read(b)
}

func header(key string) []byte {
	name := key
	if i := strings.IndexByte(name, '#'); i >= 0 {
		name = name[:i]
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".docx", ".xlsx", ".zip":
		return []byte("PK\x03\x04")
	case ".pdf":
		return []byte("%PDF-1.7\n")
	case ".jpg":
		return []byte{0xFF, 0xD8, 0xFF, 0xE0}
	case ".xml":
		return []byte("<?xml version=\"1.0\"?>\n")
	}
	return nil
}

// Name pools. Client names cover the name styles of HARNESS.md section 3.
var (
	plainClients = []string{
		"Abraham Textiles", "Bharat Steels", "Cherian Exports", "Devi Pharma", "Eapen Motors", "Francis Hotels",
		"George Spices", "Hari Builders", "Indira Garments", "Jacob Rubber", "Krishna Agencies", "Lakshmi Gold",
		"Mathew Plantations", "Nirmal Foods", "Oommen Logistics", "Pillai Constructions", "Quilon Cashew",
		"Rajan Medicals", "Sreedhar Traders", "Thomas Kuruvilla", "Unni Electricals", "Varkey Associates",
		"Warrier Clinic", "Xavier Fisheries", "Yesudas Prints", "Zacharia Tiles",
	}
	malayalamClients = []string{
		"രാമകൃഷ്ണൻ ട്രേഡേഴ്സ്", "അനിൽ കുമാർ", "മാത്യു ആൻഡ് സൺസ്", "ശ്രീലക്ഷ്മി ടെക്സ്റ്റൈൽസ്", "കേരള കാഷ്യു",
	}
	specialClients = []string{
		"Kumar & Sons [Pvt] Ltd", "Joseph {Family Trust}", "Varghese #12 Branch", "Nair; Menon Traders",
		"Pillai + Co", "Menon ^ Associates", "$Dollar Exports (US)", "St. Mary's Hospital",
	}
	subFolders = []string{"GST", "Income Tax", "Audit", "TDS", "Correspondence", "Bank Statements", "ROC"}
	docWords   = []string{
		"Invoice", "Ledger", "Return", "Notice", "Reply", "Computation", "Balance Sheet", "P&L", "Form 16",
		"GSTR-3B", "GSTR-1", "Challan", "Agreement", "Minutes", "Engagement Letter", "Working", "Reconciliation",
		"Statement", "Certificate", "Form 26AS", "Audit Report", "Board Resolution",
	}
	months    = []string{"Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec", "Jan", "Feb", "Mar"}
	longParts = []string{
		"Correspondence with the Assessing Officer regarding the scrutiny assessment proceedings",
		"Supporting documents submitted in response to the notice under section 143(2) of the Income Tax Act",
		"Final reply with annexures and reconciliation statements as filed on the income tax portal",
	}
)

func pick[T any](r *rand.Rand, list []T) T { return list[r.IntN(len(list))] }

// pickWeighted picks a kind by weight. Kinds with weight 0 are never picked.
func pickWeighted(r *rand.Rand, kinds []string, weights []float64) string {
	var total float64
	for _, w := range weights {
		total += w
	}
	if total <= 0 {
		return kinds[0]
	}
	x := r.Float64() * total
	for i, w := range weights {
		if x < w {
			return kinds[i]
		}
		x -= w
	}
	return kinds[len(kinds)-1]
}

// docName returns a document file name of the given kind.
func docName(r *rand.Rand, kind string) string {
	w := pick(r, docWords)
	switch r.IntN(4) {
	case 0:
		return fmt.Sprintf("%s %s %d.%s", w, pick(r, months), 2020+r.IntN(8), kind)
	case 1:
		return fmt.Sprintf("%s_%03d.%s", strings.ReplaceAll(w, " ", "_"), r.IntN(1000), kind)
	case 2:
		return fmt.Sprintf("%s - final (%d).%s", w, 1+r.IntN(4), kind)
	default:
		return fmt.Sprintf("%s %s.%s", w, pick(r, months), kind)
	}
}

// lockFileName returns the Office owner file name for a document ("~$" and the name, shortened as
// Word does for long names).
func lockFileName(name string) string {
	runes := []rune(name)
	if len(runes) > 8 {
		return "~$" + string(runes[2:])
	}
	return "~$" + name
}

// Never-backed-up names (CORE-11): Office lock and temporary files, Thumbs.db, desktop.ini.
func isExcludedName(name string) bool {
	n := strings.ToLower(name)
	return strings.HasPrefix(n, "~$") || (strings.HasPrefix(n, "~wrl") && strings.HasSuffix(n, ".tmp")) ||
		n == "thumbs.db" || n == "desktop.ini"
}
