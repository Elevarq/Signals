package collector

import (
	"github.com/elevarq/signals/internal/db"
	"github.com/elevarq/signals/internal/pgqueries"
	"testing"
)

func TestOnlyPrivilegeRetries(t *testing.T) {
	due := []pgqueries.QueryDef{{ID: "optional"}}
	for _, reason := range []string{reasonPrivilegeOwnerOnly, reasonPrivilegeRestricted, reasonPrivilegeColumnFiltered} {
		prior := []db.QueryRun{{QueryID: "optional", Status: "skipped", Reason: reason}}
		if !onlyPrivilegeRetries(due, prior) {
			t.Errorf("missed %s", reason)
		}
		if onlyPrivilegeRetries(append(due, pgqueries.QueryDef{ID: "new"}), prior) {
			t.Fatal("deferred new work")
		}
	}
	for _, r := range []db.QueryRun{{Status: "failed"}, {Status: "success"}, {Status: "skipped", Reason: reasonBudgetExhausted}, {Status: "skipped", Reason: reasonConnectionLost}, {Status: "skipped", Reason: "permission_denied"}} {
		r.QueryID = "optional"
		if onlyPrivilegeRetries(due, []db.QueryRun{r}) {
			t.Errorf("deferred %s/%s", r.Status, r.Reason)
		}
	}
}
