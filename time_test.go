package main

import (
	"testing"
	"time"
)

func TestTimeWords(t *testing.T) {
	oldZone, oldClock := time.Local, clock
	defer func() { time.Local, clock = oldZone, oldClock }()
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skip(err)
	}
	time.Local = paris
	clock = func() time.Time { return time.Date(2026, 12, 13, 15, 4, 5, 0, paris) }

	for in, want := range map[string]string{
		`now datetime today datetime`:                        `"2026-12-13 15:04:05" "2026-12-13 00:00:00"`,
		`now year now month now day now weekday`:             `2026 12 13 "Sunday"`,
		`today "2026-12-25" >date days-between`:              `12`,
		`"2026-03-28 12:00" >date 1 add-days datetime`:       `"2026-03-29 12:00:00"`,
		`"2026-03-28" >date "2026-03-30" >date days-between`: `2`,
	} {
		vm := newTestVM(t)
		if err := vm.Run(in); err != nil {
			t.Error(in, err)
		} else if got := inline(vm); got != "stack: [ "+want+" ]" {
			t.Error(in, "got", got, "want", want)
		}
	}
	for _, in := range []string{`"2026-02-30" >date`, `1e30 year`, `now 1.5 add-days`} {
		if err := newTestVM(t).Run(in); err == nil {
			t.Error(in, "expected an error")
		}
	}
}
