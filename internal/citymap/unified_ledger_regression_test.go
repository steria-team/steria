package citymap

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
)

func TestIndependentReviewStaleMask(t *testing.T) {
	for _, all := range []bool{false, true} {
		t.Run(fmt.Sprintf("all_newly_known_%v", all), func(t *testing.T) {
			m := unifiedMap(t, 1)
			var freeReads, providerCalls atomic.Int32
			m.SetUnifiedFreeClaims(func(city, id string) map[string][]Fact {
				if freeReads.Add(1) <= 2 {
					return nil
				}
				out := map[string][]Fact{"years": {uf("1920", "https://public.example/free")}}
				if all {
					for _, f := range unifiedFields {
						out[f] = []Fact{uf("Known "+f, "https://public.example/free")}
					}
				}
				return out
			})
			seen := make(chan []string, 1)
			if e := m.EnableUnifiedResearch(t.TempDir(), 5, 100, 600000, true, func(ctx context.Context, r ResearchRequest, s func(string)) (ResearchResult, error) {
				providerCalls.Add(1)
				seen <- r.UnifiedFields
				return ResearchResult{}, nil
			}); e != nil {
				t.Fatal(e)
			}
			if d, c, e := m.UnifiedStart("samui", unifiedOne, "user", false, nil, nil); c != 202 || e != nil {
				t.Fatalf("admit %d %v %+v", c, e, d)
			}
			want := "partial"
			if all {
				want = "known"
			}
			d := unifiedWait(t, m, unifiedOne, want)
			if all {
				if providerCalls.Load() != 0 {
					t.Fatal("paid when all became known")
				}
			} else {
				if providerCalls.Load() != 1 {
					t.Fatalf("expected 1 provider call; got %d", providerCalls.Load())
				}
				fields := <-seen
				if fieldIn(fields, "years") {
					t.Fatalf("stale field requested: %v", fields)
				}
			}
			if d.BuildingFacts["years"].Confidence != "source_reported" {
				t.Fatalf("free fact overwritten: %+v", d.BuildingFacts["years"])
			}
		})
	}
}
func TestIndependentReviewUnknownCostAndNoRetry(t *testing.T) {
	m := unifiedMap(t, 1)
	var dispatches atomic.Int32
	if e := m.EnableUnifiedResearch(t.TempDir(), 5, 100, 600000, true, func(ctx context.Context, r ResearchRequest, s func(string)) (ResearchResult, error) {
		dispatches.Add(1)
		finish, e := ReserveUnifiedProviderCall(ctx, "flash_extract", 1300)
		if e != nil {
			return ResearchResult{}, e
		}
		return ResearchResult{}, finish(UnifiedCallOutcome{HTTPStatus: 200})
	}); e != nil {
		t.Fatal(e)
	}
	if _, code, e := m.UnifiedStart("samui", unifiedOne, "user", false, nil, nil); code != 202 || e != nil {
		t.Fatal(code, e)
	}
	unifiedWait(t, m, unifiedOne, "unknown")
	usage, ok := m.UnifiedUsage("", 0, 100)
	if !ok || usage.JobReservedMilliRub != 3000 || usage.UnknownCallExposureMilliRub != 1300 || usage.ObservedEstimatedMilliRub != 0 || usage.CallCount != 1 {
		t.Fatalf("unknown spend mislabeled %+v", usage)
	}
	if d, c, e := m.UnifiedStart("samui", unifiedOne, "owner", true, nil, nil); c != 200 || e != nil || d.Status != "unknown" || dispatches.Load() != 1 {
		t.Fatal(d, c, e, dispatches.Load())
	}
}
func TestIndependentReviewConcurrentOwnerAndOrdinaryBudget(t *testing.T) {
	m := unifiedMap(t, 3)
	release := make(chan struct{})
	if e := m.EnableUnifiedResearch(t.TempDir(), 5, 100, 3000, true, func(ctx context.Context, r ResearchRequest, s func(string)) (ResearchResult, error) {
		<-release
		return ResearchResult{}, nil
	}); e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	var accepted, denied atomic.Int32
	for i := 1; i <= 3; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			d, c, e := m.UnifiedStart("samui", fmt.Sprintf("samui-osm-way-%d", i), fmt.Sprintf("user-%d", i), i == 1, nil, nil)
			if e != nil {
				t.Error(e)
				return
			}
			if c == 202 {
				accepted.Add(1)
			} else if c == 429 && d.Reason == "budget_exhausted" {
				denied.Add(1)
			} else {
				t.Errorf("unexpected %d %+v", c, d)
			}
		}(i)
	}
	wg.Wait()
	close(release)
	if accepted.Load() != 1 || denied.Load() != 2 {
		t.Fatal(accepted.Load(), denied.Load())
	}
}
