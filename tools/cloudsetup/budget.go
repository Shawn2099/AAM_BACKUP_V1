package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// Budget alert (menu option 5): a monthly budget on the billing account for the client's project, with e-mails at 50%,
// 90% and 100%. Google sends them to the billing administrators and billing users of the account (the default
// recipients). gcloud billing budgets needs the Billing Budget API: the tool turns it on in the client's project and
// uses that project for the quota (--billing-project).

const budgetAPI = "billingbudgets.googleapis.com"

// BudgetThresholds are the alert points.
var BudgetThresholds = []string{"0.5", "0.9", "1.0"}

// BudgetName is the display name of our budget (Google allows 60 characters).
func BudgetName(project string) string {
	n := "AAM Backup " + project
	if len(n) > 60 {
		n = n[:60]
	}
	return n
}

type gBudget struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Amount      struct {
		SpecifiedAmount *struct {
			CurrencyCode string `json:"currencyCode"`
			Units        string `json:"units"`
		} `json:"specifiedAmount"`
	} `json:"amount"`
}

// ValidAmount checks a whole amount above zero.
func ValidAmount(s string) error {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 1 || n > 100000000 {
		return fmt.Errorf("Type a whole amount above 0, for example 1000.")
	}
	return nil
}

// Budget is menu option 5.
func (a *App) Budget(ctx context.Context) {
	a.say("BUDGET ALERT")
	t, err := a.FindTarget(ctx)
	if err != nil {
		a.fail("Cannot find the cloud storage", err)
		return
	}
	acct, err := a.C.ProjectBilling(ctx, t.Project)
	if err != nil {
		a.fail("Cannot read the billing account of the project", err)
		return
	}
	if acct == "" {
		a.say("  The project %s has no billing account. Run option 1, Set up, first.", t.Project)
		return
	}
	ba, err := a.C.BillingAccount(ctx, acct)
	if err != nil {
		a.fail("Cannot read the billing account", err)
		return
	}
	cur := ba.CurrencyCode
	if cur == "" {
		cur = "INR"
	}
	a.say("  Billing account: %s (%s). Its currency: %s.", nz(ba.DisplayName, billingID(acct)), billingID(acct), cur)
	a.say("  Turning on the Billing Budget API in the project ...")
	if err := a.C.EnableServices(ctx, t.Project, []string{budgetAPI}); err != nil {
		a.fail("  The Billing Budget API cannot be turned on", err)
		return
	}
	existing, err := a.findBudget(ctx, acct, t.Project)
	if err != nil {
		a.fail("Cannot list the budgets", err)
		return
	}
	def := ""
	if existing != nil && existing.Amount.SpecifiedAmount != nil {
		def = existing.Amount.SpecifiedAmount.Units
		a.say("  The budget %q is already there: %s %s a month.", existing.DisplayName, def, existing.Amount.SpecifiedAmount.CurrencyCode)
	}
	a.say("  Google sends an e-mail to the billing administrators of the account when the cost of the project reaches 50%%, 90%% and 100%% of the amount in a month.")
	a.say("  A budget does NOT stop the backup or the cost. It only warns.")
	amt, err := a.Pr.AskValid("  Monthly amount in "+cur+" (empty line: stop)", def, func(s string) error {
		if strings.TrimSpace(s) == "" {
			return nil
		}
		return ValidAmount(s)
	})
	if err != nil || strings.TrimSpace(amt) == "" {
		a.say("  Nothing changed.")
		return
	}
	if err := a.SetBudget(ctx, acct, t.Project, strings.TrimSpace(amt)+cur, existing); err != nil {
		a.fail("  The budget was not saved", err)
		return
	}
	a.say("  Budget saved: %s %s a month for the project %s. Alerts at 50%%, 90%% and 100%%.", strings.TrimSpace(amt), cur, t.Project)
}

func (a *App) findBudget(ctx context.Context, acct, project string) (*gBudget, error) {
	var bs []gBudget
	if err := a.C.runJSON(ctx, &bs, "billing", "budgets", "list", "--billing-account="+billingID(acct), "--billing-project="+project); err != nil {
		return nil, err
	}
	for i := range bs {
		if bs[i].DisplayName == BudgetName(project) {
			return &bs[i], nil
		}
	}
	return nil, nil
}

// SetBudget makes our budget, or updates it when it is there. amount is "<number><currency>", for example 1000INR.
func (a *App) SetBudget(ctx context.Context, acct, project, amount string, existing *gBudget) error {
	if existing == nil {
		args := []string{"billing", "budgets", "create", "--billing-account=" + billingID(acct), "--display-name=" + BudgetName(project),
			"--budget-amount=" + amount, "--filter-projects=projects/" + project}
		for _, p := range BudgetThresholds {
			args = append(args, "--threshold-rule=percent="+p)
		}
		_, err := a.C.run(ctx, append(args, "--billing-project="+project, "--format=none")...)
		return err
	}
	id := existing.Name[strings.LastIndex(existing.Name, "/")+1:]
	args := []string{"billing", "budgets", "update", id, "--billing-account=" + billingID(acct), "--budget-amount=" + amount,
		"--filter-projects=projects/" + project, "--clear-threshold-rules"}
	for _, p := range BudgetThresholds {
		args = append(args, "--add-threshold-rule=percent="+p)
	}
	_, err := a.C.run(ctx, append(args, "--billing-project="+project, "--format=none")...)
	return err
}
