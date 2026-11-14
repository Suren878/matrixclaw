package controlplane

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Suren878/matrixclaw/internal/core"
)

func budgetDaemon(t *testing.T, report core.SessionBudgetReport) (*fakeDaemon, *[]core.SessionBudget) {
	var saved []core.SessionBudget
	daemon := newFakeDaemon(t).
		on("GET /v1/sessions/{id}/budget", func(*http.Request) any { return core.SessionBudgetResponse{Budget: report} }).
		on("PUT /v1/sessions/{id}/budget", func(r *http.Request) any {
			budget := decode[core.SessionBudget](r)
			saved = append(saved, budget)
			report.Override = budget
			if budget.Steps != nil {
				report.Steps = *budget.Steps
			}
			return core.SessionBudgetResponse{Budget: report}
		})
	return daemon, &saved
}

func TestBudgetCommandShowsTheEffectiveBudget(t *testing.T) {
	daemon, saved := budgetDaemon(t, core.SessionBudgetReport{SessionID: "s1", Steps: 32, ActiveSeconds: 4 * 3600})

	result := daemon.run("/budget")

	want := "Steps: 32 (default)\nActive time: 4h (default)\nTokens: unlimited (default)"
	if !isScreen[InfoData](result) || !strings.HasPrefix(screenOf[InfoData](t, result).Text, want) || len(*saved) != 0 {
		t.Fatalf("info = %+v, want text starting with:\n%s", screenOf[InfoData](t, result), want)
	}
}

func TestBudgetCommandChangesOneLimit(t *testing.T) {
	steps := 50
	for _, tc := range []struct {
		command string
		check   func(core.SessionBudget) bool
	}{
		{"/budget steps 50", func(b core.SessionBudget) bool { return b.Steps != nil && *b.Steps == 50 }},
		{"/budget time 90m", func(b core.SessionBudget) bool {
			return b.ActiveSeconds != nil && *b.ActiveSeconds == 5400 && b.Steps != nil
		}},
		{"/budget tokens off", func(b core.SessionBudget) bool { return b.Tokens != nil && *b.Tokens == 0 }},
		{"/budget reset", func(b core.SessionBudget) bool { return b.IsZero() }},
	} {
		daemon, saved := budgetDaemon(t, core.SessionBudgetReport{SessionID: "s1", Override: core.SessionBudget{Steps: &steps}})

		result := daemon.run(tc.command)

		if !isScreen[InfoData](result) || len(*saved) != 1 || !tc.check((*saved)[0]) {
			t.Errorf("%s: result = %+v saved = %+v", tc.command, result, *saved)
		}
	}
}

func TestBudgetCommandRejectsBadInput(t *testing.T) {
	for _, command := range []string{"/budget steps 0", "/budget time soon", "/budget speed 3"} {
		daemon, saved := budgetDaemon(t, core.SessionBudgetReport{})

		if result := daemon.run(command); result.Text() != budgetUsage || len(*saved) != 0 {
			t.Errorf("%s: result = %+v saved = %+v", command, result, *saved)
		}
	}
}

func TestBudgetSpendSetsTheSessionsLimitAndAMembersResetKeepsIt(t *testing.T) {
	limit := 5.0
	for _, tc := range []struct {
		role    core.Role
		command string
		want    *float64
	}{
		{core.RoleOwner, "/budget spend $2.50", ptr(2.5)},
		{core.RoleOwner, "/budget spend off", ptr(0.0)},
		{core.RoleOwner, "/budget reset", nil},
		{core.RoleMember, "/budget reset", &limit},
	} {
		daemon, saved := budgetDaemon(t, core.SessionBudgetReport{SessionID: "s1", Override: core.SessionBudget{SpendUSD: &limit}})

		daemon.runAs(tc.role, tc.command)

		if len(*saved) != 1 || !(*saved)[0].SameSpend(core.SessionBudget{SpendUSD: tc.want}) {
			t.Errorf("%s %s: saved = %+v", tc.role, tc.command, *saved)
		}
	}
	daemon, saved := budgetDaemon(t, core.SessionBudgetReport{SessionID: "s1"})
	if result := daemon.run("/budget spend -1"); len(*saved) != 0 || !strings.Contains(result.Text(), "spend 5.00") {
		t.Fatalf("negative spend: result = %+v saved = %+v", result, *saved)
	}
}

func ptr[T any](value T) *T { return &value }
