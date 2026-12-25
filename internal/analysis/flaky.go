package analysis

import (
	"fmt"
	"math"
	"sort"

	"github.com/jhl-labs/test-cli/internal/model"
)

// Flaky-candidate thresholds.
const maxFlakyTests = 50
const maxRecentStatuses = 12
const minFlakyObservations = 3
const flakyHighFailures = 2
const flakyHighRatePct = 50

// observe folds one run's status for the test into the tally, keeping only
// the most recent statuses.
func observe(test *model.FlakyTest, status string) {
	test.Observations++
	switch status {
	case model.StatusPassed:
		test.Passed++
	case model.StatusFailed, model.StatusError:
		test.Failed++
	case model.StatusSkipped:
		test.Skipped++
	}
	test.RecentStatuses = append(test.RecentStatuses, status)
	if len(test.RecentStatuses) > maxRecentStatuses {
		test.RecentStatuses = test.RecentStatuses[len(test.RecentStatuses)-maxRecentStatuses:]
	}
}

func flakyTests(runs []*model.Report) []model.FlakyTest {
	byTest := map[string]*model.FlakyTest{}
	for _, run := range runs {
		for key, state := range testStatuses(run) {
			test := byTest[key]
			if test == nil {
				test = &model.FlakyTest{Language: state.language, Suite: state.suite, Classname: state.classname, Name: state.name}
				byTest[key] = test
			}
			observe(test, state.status)
		}
	}
	var out []model.FlakyTest
	for _, test := range byTest {
		// A candidate both passed and failed across enough observations.
		if test.Observations < minFlakyObservations || test.Passed == 0 || test.Failed == 0 {
			continue
		}
		test.FlakeRatePct = math.Round(float64(test.Failed)/float64(test.Passed+test.Failed)*1000) / 10
		out = append(out, *test)
	}
	sort.SliceStable(out, func(i, j int) bool { return flakyBefore(out[i], out[j]) })
	return capped(out, maxFlakyTests)
}

func flakyBefore(a, b model.FlakyTest) bool {
	if a.Failed != b.Failed {
		return a.Failed > b.Failed
	}
	if a.FlakeRatePct != b.FlakeRatePct {
		return a.FlakeRatePct > b.FlakeRatePct
	}
	return a.Language+"\x00"+a.Suite+"\x00"+a.Name < b.Language+"\x00"+b.Suite+"\x00"+b.Name
}

func flakyFindings(history *model.QualityHistory) []model.QualityFinding {
	if len(history.FlakyTests) == 0 {
		return nil
	}
	severity := severityMedium
	for _, test := range history.FlakyTests {
		if test.Failed >= flakyHighFailures || test.FlakeRatePct >= flakyHighRatePct {
			severity = severityHigh
			break
		}
	}
	return []model.QualityFinding{{ID: "FLAKY-001", Severity: severity, Category: "flakiness", Title: "Repeated pass/fail transitions", Detail: "Tests changed between passing and failing states across at least three observed runs.", Evidence: fmt.Sprintf("%d flaky candidate(s) across %d runs", len(history.FlakyTests), history.Runs), Recommendation: "Remove shared-state, timing, order, and environment sensitivity; keep the test quarantined only with an owner and expiry."}}
}
