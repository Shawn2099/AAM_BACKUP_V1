package main

import (
	"context"
	"errors"
	"fmt"
)

// Preflight checks what Google needs BEFORE the tool changes anything:
// the Terms of Service (seen when a first call fails), a billing account, and
// that the account is open. When one is missing it opens the exact Google
// page in the private window, says in one line what to click, waits for
// Enter and checks again. It returns the billing accounts that can be used.
func Preflight(ctx context.Context, g *Guide, cloud Cloud) ([]BillingAccount, error) {
	max := 6
	if g != nil && g.MaxPages > 0 {
		max = g.MaxPages
	}
	page := func(p *Problem) bool { return g != nil && g.Page(p) }

	// Terms of Service: a new account fails on the first project call.
	for i := 0; ; i++ {
		_, err := cloud.ListProjects(ctx)
		p := Classify(err)
		if p == nil || p.Class != ClassPage || i >= max || !page(p) {
			break // other errors are handled by the project step
		}
	}

	for i := 0; ; i++ {
		accts, err := cloud.ListBillingAccounts(ctx)
		if err != nil {
			p := Classify(err)
			if p != nil && p.Class == ClassPage && i < max && page(p) {
				continue
			}
			return nil, fmt.Errorf("I cannot list the billing accounts: %s", errText(err))
		}
		if len(accts) > 0 {
			return accts, nil
		}
		closed, _ := cloud.ListClosedBillingAccounts(ctx)
		p := ProblemByKey("billing-none")
		if len(closed) > 0 {
			p = ProblemByKey("billing-closed")
		}
		if i >= max || !page(p) {
			return nil, errors.New(noBilling)
		}
	}
}
