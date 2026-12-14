package cli

import (
	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/setup"
)

// logSetupResult writes the outcome of install, upgrade, rollback or uninstall to the app log (F17): one line per
// step and one for the whole verb. The report text goes to the console as before; this makes the log tell the
// same. A step detail names system facts (folders, tasks, services), never a client file.
func logSetupResult(env Env, verb string, res setup.Result) {
	if env.Log == nil {
		return
	}
	for _, st := range res.Steps {
		if st.State == "failed" {
			env.Log.Warn("setup step", applog.KeyFileOnly, true, "event", "setup", "verb", verb, "step", st.Name, "state", st.State, "detail", st.Detail)
		} else {
			env.Log.Info("setup step", applog.KeyFileOnly, true, "event", "setup", "verb", verb, "step", st.Name, "state", st.State, "detail", st.Detail)
		}
	}
	env.Log.Info("setup result", applog.KeyFileOnly, true, "event", "setup", "verb", verb, "exit", res.Exit, "warned", res.Warned, "version", buildinfo.Version)
}
