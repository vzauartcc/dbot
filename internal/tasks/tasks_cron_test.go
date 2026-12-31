package tasks

import (
	"context"
	"testing"
	"time"

	cron "github.com/netresearch/go-cron"
)

const layout = "2006-01-02 15:04 MST"

// Golden fire times produced by robfig/cron v3 (the library replaced here) for
// the schedules registered in SetupTasks, in America/Chicago.
var goldenFromSpringForward = map[string][]string{
	"5-59/10 * * * *": {
		"2026-03-08 01:05 CST", "2026-03-08 01:15 CST",
		"2026-03-08 01:25 CST", "2026-03-08 01:35 CST",
	},
	"1 * * * *": {
		"2026-03-08 01:01 CST", "2026-03-08 03:01 CDT",
		"2026-03-08 04:01 CDT", "2026-03-08 05:01 CDT",
	},
	"* * * * *": {
		"2026-03-08 00:59 CST", "2026-03-08 01:00 CST",
		"2026-03-08 01:01 CST", "2026-03-08 01:02 CST",
	},
	"12 3 * * *": {
		"2026-03-08 03:12 CDT", "2026-03-09 03:12 CDT",
		"2026-03-10 03:12 CDT", "2026-03-11 03:12 CDT",
	},
	"*/14 * * * *": {
		"2026-03-08 01:00 CST", "2026-03-08 01:14 CST",
		"2026-03-08 01:28 CST", "2026-03-08 01:42 CST",
	},
}

var goldenFromFallBack = map[string][]string{
	"5-59/10 * * * *": {
		"2026-11-01 01:05 CDT", "2026-11-01 01:15 CDT",
		"2026-11-01 01:25 CDT", "2026-11-01 01:35 CDT",
	},
	"1 * * * *": {
		"2026-11-01 01:01 CDT", "2026-11-01 01:01 CST",
		"2026-11-01 02:01 CST", "2026-11-01 03:01 CST",
	},
	"* * * * *": {
		"2026-11-01 00:59 CDT", "2026-11-01 01:00 CDT",
		"2026-11-01 01:01 CDT", "2026-11-01 01:02 CDT",
	},
	"12 3 * * *": {
		"2026-11-01 03:12 CST", "2026-11-02 03:12 CST",
		"2026-11-03 03:12 CST", "2026-11-04 03:12 CST",
	},
	"*/14 * * * *": {
		"2026-11-01 01:00 CDT", "2026-11-01 01:14 CDT",
		"2026-11-01 01:28 CDT", "2026-11-01 01:42 CDT",
	},
}

func testRunner() *cron.Cron {
	loc, err := time.LoadLocation("America/Chicago")
	if err != nil {
		panic(err)
	}

	runner := cron.New(cron.WithLocation(loc))
	registerTasks(context.Background(), runner, context.Background(), &Manager{})

	return runner
}

func TestSetupTasksRegistration(t *testing.T) {
	runner := testRunner()

	entries := runner.Entries()
	if len(entries) != 5 {
		t.Fatalf("expected 5 registered tasks, got %d", len(entries))
	}

	loc, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().In(loc)
	for _, entry := range entries {
		if entry.Schedule == nil {
			t.Fatal("registered entry has nil schedule")
		}
		next := entry.Schedule.Next(now)
		if next.IsZero() {
			t.Error("registered entry never fires")
		}
		if got := next.Location().String(); got != "America/Chicago" {
			t.Errorf("next fire time not in America/Chicago: %q", got)
		}
	}
}

func TestSetupTasksFireTimesMatchRobfigGolden(t *testing.T) {
	loc, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name   string
		from   time.Time
		golden map[string][]string
	}{
		{
			name:   "spring forward",
			from:   time.Date(2026, 3, 8, 0, 58, 0, 0, loc),
			golden: goldenFromSpringForward,
		},
		{
			name:   "fall back",
			from:   time.Date(2026, 11, 1, 0, 58, 0, 0, loc),
			golden: goldenFromFallBack,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := testRunner()
			entries := runner.Entries()

			remaining := make(map[string][]string, len(tc.golden))
			for spec, times := range tc.golden {
				remaining[spec] = times
			}

			for _, entry := range entries {
				got := nextFireTimes(entry.Schedule.Next, tc.from, 4)

				matched := ""
				for spec, want := range remaining {
					if equalStrings(got, want) {
						matched = spec
						break
					}
				}
				if matched == "" {
					t.Fatalf("no golden schedule matches fire times %v", got)
				}
				delete(remaining, matched)
			}

			if len(remaining) != 0 {
				t.Fatalf("golden schedules never registered: %v", remaining)
			}
		})
	}
}

func nextFireTimes(next func(time.Time) time.Time, from time.Time, count int) []string {
	out := make([]string, 0, count)
	cur := from
	for range count {
		cur = next(cur)
		out = append(out, cur.Format(layout))
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
