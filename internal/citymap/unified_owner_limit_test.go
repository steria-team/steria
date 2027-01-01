package citymap

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestOwnerAloneHasHigherSearchCeilings(t *testing.T) {
	m := unifiedMap(t, 1)
	m.SetUnifiedOwnerBudget(1000000)
	unused := func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		t.Error("nothing may be dispatched")
		return ResearchResult{}, errors.New("not used")
	}
	m.SetUnifiedFreeProvider(unused)
	if e := m.EnableUnifiedResearch(t.TempDir(), 5, 100, 600000, true, unused); e != nil {
		t.Fatal(e)
	}
	u := m.unified
	day := u.now().UTC().Format(time.DateOnly)
	fill := func(jobs, free int) {
		u.mu.Lock()
		defer u.mu.Unlock()
		clear(u.db.Jobs)
		clear(u.db.Free)
		for i := range jobs {
			u.db.Jobs[fmt.Sprintf("samui/other-%d", i)] = unifiedJob{Day: day, Owner: true, ReserveMilliRub: UnifiedJobReserveMilliRub}
		}
		for i := range free {
			u.db.Free[fmt.Sprintf("samui/other-%d", i)] = unifiedFreeJob{Day: day}
		}
	}
	read := func(owner bool) UnifiedDetail {
		d, ok := m.UnifiedRead("samui", unifiedOne, "someone", owner, nil, nil)
		if !ok {
			t.Fatal("no building")
		}
		return d
	}

	fill(200, 200) // 600 RUB reserved, 200 free checks made
	if d := read(false); d.SearchAvailable || d.Reason != "budget_exhausted" || d.Quota.BudgetRemainingMilliRub != 0 || d.FreeSearchAvailable {
		t.Fatalf("visitor ceilings moved: %+v", d)
	}
	if d := read(true); !d.SearchAvailable || d.Quota.BudgetRemainingMilliRub != 400000 || !d.FreeSearchAvailable {
		t.Fatalf("owner stopped at the common ceilings: %+v", d)
	}
	if usage, ok := m.UnifiedUsage(day, 0, 1); !ok || usage.BudgetMilliRub != 1000000 {
		t.Fatalf("usage shows %d", usage.BudgetMilliRub)
	}

	fill(333, 1000) // 999 RUB: one more job of 3 RUB does not fit
	if d, code, e := m.UnifiedStart("samui", unifiedOne, "someone", true, nil, nil); e != nil || code < 400 || d.Reason != "budget_exhausted" || d.FreeSearchAvailable {
		t.Fatalf("owner ceiling does not hold: %d %v %+v", code, e, d)
	}
}
