package core

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/Suren878/matrixclaw/internal/agent"
)

// location is the daemon's timezone, where a spend day starts at midnight.
func (c *Core) location() *time.Location {
	if c.promptEnv.Timezone != nil {
		return c.promptEnv.Timezone
	}
	return time.UTC
}

// dayStart is the midnight that starts the day of at in the daemon's timezone.
func (c *Core) dayStart(at time.Time) time.Time {
	year, month, day := at.In(c.location()).Date()
	return time.Date(year, month, day, 0, 0, 0, 0, c.location())
}

// rootSession is the top-level session above a subagent session, or session;
// a parent that is gone ends the climb.
func (c *Core) rootSession(ctx context.Context, session Session) (Session, error) {
	seen := map[string]bool{session.ID: true}
	for session.ParentSessionID != "" && !seen[session.ParentSessionID] {
		parent, err := c.store.GetSession(ctx, session.ParentSessionID)
		if errors.Is(err, ErrNotFound) {
			return session, nil
		}
		if err != nil {
			return Session{}, err
		}
		seen[parent.ID], session = true, parent
	}
	return session, nil
}

// sessionSpendLimit is the top-level session's own limit, else the daemon's.
func (c *Core) sessionSpendLimit(ctx context.Context, rootID string) (float64, error) {
	override, err := c.store.GetSessionBudget(ctx, rootID)
	if err != nil {
		return 0, err
	}
	if override.SpendUSD != nil {
		return *override.SpendUSD, nil
	}
	return c.Tuning().Spend.Session, nil
}

// spendReport is what counts against the spend limits now: today's spend of
// the daemon and, with root, the spend of that top-level session's tree.
func (c *Core) spendReport(ctx context.Context, root *Session) (SpendReport, error) {
	start := c.dayStart(c.now())
	report := SpendReport{Day: start.Format(time.DateOnly), DayLimitUSD: c.Tuning().Spend.Day}
	var err error
	if report.DaySpentUSD, err = c.store.SpentUSD(ctx, UsageFilter{Since: start}); err != nil {
		return SpendReport{}, err
	}
	if root == nil {
		return report, nil
	}
	report.RootSessionID = root.ID
	if report.SessionLimitUSD, err = c.sessionSpendLimit(ctx, root.ID); err != nil {
		return SpendReport{}, err
	}
	if report.SessionSpentUSD, err = c.store.SpentUSD(ctx, UsageFilter{SessionID: root.ID}); err != nil {
		return SpendReport{}, err
	}
	return report, nil
}

// sessionCost is the priced spend of a session with its subagents; a failed
// read is logged and counts as nothing.
func (c *Core) sessionCost(ctx context.Context, sessionID string) float64 {
	spent, err := c.store.SpentUSD(ctx, UsageFilter{SessionID: sessionID})
	if err != nil {
		log.Printf("core: read the cost of session %q: %v", sessionID, err)
	}
	return spent
}

// coreSpend checks a run's spend limits: its top-level session's (subagent
// spend counts there) and the daemon's per day.
type coreSpend struct {
	c    *Core
	root Session
}

func (s coreSpend) Check(ctx context.Context) agent.SpendCheck {
	limit, err := s.c.sessionSpendLimit(ctx, s.root.ID)
	if err == nil && limit == 0 && s.c.Tuning().Spend.Day == 0 {
		return agent.SpendCheck{}
	}
	report, err := s.c.spendReport(ctx, &s.root)
	if err != nil {
		log.Printf("core: check spend of session %q: %v", s.root.ID, err)
		return agent.SpendCheck{}
	}
	return spendCheck(report, s.c.location())
}

// spendCheck turns what counts against the limits into the engine's check.
func spendCheck(report SpendReport, loc *time.Location) agent.SpendCheck {
	session, day := report.SessionLimitUSD, report.DayLimitUSD
	switch {
	case session > 0 && report.SessionSpentUSD >= session:
		return agent.SpendCheck{
			Reached: "the session spend limit of " + FormatUSD(session),
			Notice: "This session has cost " + FormatUSD(report.SessionSpentUSD) + " of its " + FormatUSD(session) +
				" spend limit, so the run stopped. Raise the limit with /budget spend <dollars>, then send /continue.",
		}
	case day > 0 && report.DaySpentUSD >= day:
		return agent.SpendCheck{
			Reached: "the daily spend limit of " + FormatUSD(day),
			Notice: "Models have cost " + FormatUSD(report.DaySpentUSD) + " today, over the daily spend limit of " + FormatUSD(day) +
				" (daemon.spend.day), so the run stopped. The day starts again at midnight " + loc.String() + ".",
		}
	}
	var check agent.SpendCheck
	if session > 0 {
		check = agent.SpendCheck{Share: report.SessionSpentUSD / session, Left: FormatUSD(session-report.SessionSpentUSD) + " of the session spend limit"}
	}
	if day > 0 && report.DaySpentUSD/day > check.Share {
		check = agent.SpendCheck{Share: report.DaySpentUSD / day, Left: FormatUSD(day-report.DaySpentUSD) + " of the daily spend limit"}
	}
	return check
}
