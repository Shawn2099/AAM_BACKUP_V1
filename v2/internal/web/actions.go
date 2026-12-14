package web

// The "Needs Your Action" list of the dashboard: every decision prompt and open problem, most urgent first,
// with one item open in full and each of the others on one line. "Show" is a link (/status?open=<key>), not a
// fold-out, so the open item stays open when the page reloads itself.

import (
	"cmp"
	"slices"
	"strconv"
)

// The order of the list.
const (
	rankFailure   = iota // a backup problem, and a prompt that only support can end
	rankDecision         // a prompt with a button
	rankAttention        // an ACTION prompt the person ends without a button: files skipped for 3 nights (LCK-01)
	rankNote             // a warning or information item (an ACTION incident is never a note)
	rankApproved         // approved already (P2b): nothing is left to do
)

// actionItem is one item of the list. Exactly one of Prompt and Problem is set.
type actionItem struct {
	Key     string
	Open    bool
	Title   string
	Scope   string
	Chip    string // status-chip class of the one-line row
	Tag     string // the word of that chip
	Prompt  *promptView
	Problem *problemView
	rank    int
}

// actionList merges the prompts and the problems, most urgent first, and opens the item with key open, or
// the first one.
func actionList(prompts []promptView, problems []problemView, open string) []actionItem {
	var out []actionItem
	for i := range prompts {
		p := &prompts[i]
		it := actionItem{Key: p.Key, Title: p.Heading, Scope: p.Scope, Prompt: p}
		switch {
		case p.Done:
			it.rank, it.Chip, it.Tag = rankApproved, "ok", "Approved"
		case len(p.Buttons) > 0:
			it.rank, it.Chip, it.Tag = rankDecision, "warn", "Your Decision"
		case p.Note:
			it.rank, it.Chip, it.Tag = rankNote, "warn", "Note"
		case p.Attention:
			it.rank, it.Chip, it.Tag = rankAttention, "bad", "Needs Action"
		default:
			it.rank, it.Chip, it.Tag = rankFailure, "bad", "Problem"
		}
		out = append(out, it)
	}
	for i := range problems {
		p := &problems[i]
		it := actionItem{Key: p.Key, Title: p.Title, Scope: p.Scope, Problem: p, rank: rankFailure, Chip: "bad", Tag: "Problem"}
		if p.Tone == "warn" {
			it.rank, it.Chip, it.Tag = rankNote, "warn", "Note"
		}
		out = append(out, it)
	}
	slices.SortStableFunc(out, func(a, b actionItem) int { return cmp.Compare(a.rank, b.rank) })

	// Two items must not share a key, or "Show" would open the wrong one.
	seen := map[string]int{}
	for i := range out {
		key := out[i].Key
		if n := seen[key]; n > 0 {
			out[i].Key = key + "-" + strconv.Itoa(n)
		}
		seen[key]++
	}
	openItem(out, open)
	return out
}

// openItem opens the item with key in full and closes the others. An unknown key opens the first item.
func openItem(items []actionItem, key string) {
	at := max(slices.IndexFunc(items, func(it actionItem) bool { return it.Key == key }), 0)
	for i := range items {
		items[i].Open = i == at
	}
}
