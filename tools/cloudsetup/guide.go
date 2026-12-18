package main

import (
	"fmt"
	"io"
	"strings"
)

// Guide sends the person to the exact Google page when something is missing.
type Guide struct {
	Pr       *Prompter
	Out      io.Writer
	Open     func(url string) error
	MaxPages int // how many times one problem may send the person to a page
}

// Page opens the page for the problem in the private window, says in one
// line what to click, and waits for Enter. It returns false when the person
// types "stop", when the input ends, or when no one can answer (-yes).
func (g *Guide) Page(p *Problem) bool {
	fmt.Fprintf(g.Out, "\n  ! %s\n    %s\n", p.Title, p.Fix)
	if g.Pr == nil || g.Pr.Yes {
		fmt.Fprintf(g.Out, "    Open this page yourself: %s\n", p.URL)
		return false
	}
	g.show(p.URL)
	a, err := g.Pr.Ask("    Press Enter when it is done (the tool checks again), or type stop", "")
	if err != nil || strings.EqualFold(strings.TrimSpace(a), "stop") {
		return false
	}
	return true
}

// Show opens a page and says what to click. It does not wait.
func (g *Guide) show(url string) {
	if g.Open != nil {
		if err := g.Open(url); err == nil {
			fmt.Fprintf(g.Out, "    The page opened in the private window: %s\n", url)
			return
		}
	}
	fmt.Fprintf(g.Out, "    Open this address in the private window: %s\n", url)
}

// Wait opens a page, says the line, and waits for Enter.
func (g *Guide) Wait(url, line string) {
	fmt.Fprintf(g.Out, "\n  %s\n", line)
	if url != "" {
		g.show(url)
	}
	if g.Pr != nil && !g.Pr.Yes {
		_, _ = g.Pr.Ask("    Press Enter when it is done", "")
	}
}
