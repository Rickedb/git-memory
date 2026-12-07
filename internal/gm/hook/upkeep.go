package hook

import (
	"strconv"
	"strings"
	"time"

	"github.com/Rickedb/git-memory/internal/gm/core"
)

// purgeSuperseded removes the pages that were superseded for longer than the project allows (see core.VerifyConfig). The
// caller holds the memory repository's lock; a failure is logged and never reaches the agent.
func purgeSuperseded(p *core.Project) {
	if err := core.CatchAll(func() { p.PurgeSuperseded(core.ReadVerifyConfig(p.Mem), time.Now()) }); err != nil {
		logError(p.Root, err)
	}
}

// verifyKick starts the background check (Claude Code, headless: see core.StartVerifier) when the project has the upkeep
// on and none was started in the last few days. It never waits for it and never fails the hook.
func verifyKick(p *core.Project) {
	_ = core.CatchAll(func() {
		cfg := core.ReadVerifyConfig(p.Mem)
		if !cfg.Enabled || !core.VerifyDue(p.Data, cfg.EveryDays) {
			return
		}
		now := time.Now()
		core.StartVerifier(p, p.PagesToVerify(cfg, now), now)
	})
}

// upkeepNotice says what the upkeep did since it was last said: the pages it superseded after checking them and the ones
// it removed. It goes to the agent, which tells the user, and carries the way to undo it. "" when there is nothing.
func upkeepNotice(p *core.Project) string {
	var done []core.Upkeep
	if err := core.CatchAll(func() { done = core.TakeUpkeep(p.Data) }); err != nil || len(done) == 0 {
		return ""
	}
	cli := launcherCLI()
	cfg := core.ReadVerifyConfig(p.Mem)
	lines := []string{"Memory upkeep: git-memory did this on its own since the last session (tell the user about it, briefly, in your next reply):"}
	for _, u := range done {
		line := "- "
		switch u.Action {
		case "superseded":
			line += "Superseded after checking it: " + quote(u.Title) + " (" + u.Path + ")"
			if u.Reason != "" {
				line += ": " + u.Reason
			}
			if u.By != "" {
				line += ". Replaced by " + u.By
			}
			line += ". If it should stay, the user can ask you to keep it (`" + cli + " keep " + u.Path + "`)."
		case "removed":
			line += "Removed, superseded for over " + strconv.Itoa(cfg.KeepDays) + " days: " + quote(u.Title) + " (" + u.Path + "); it is still in the memory repository's git history."
		default:
			continue
		}
		lines = append(lines, line)
	}
	lines = append(lines, "The checking and the removal can be turned off or tuned: `git-memory agent verify off`, `--keep-days <n>`, `--every-days <n>`.")
	return strings.Join(lines, "\n")
}

func quote(s string) string { return `"` + s + `"` }
