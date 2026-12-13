package main

import (
	"fmt"
	"math"
	"time"
)

// Times are numbers: seconds since 1970-01-01 UTC. Calendar words use the local time zone.

var clock = time.Now // replaced in tests

// maxStamp keeps timestamps within years that print with four digits.
const minStamp, maxStamp = -62_000_000_000, 253_000_000_000

func toTime(v Value) (time.Time, error) {
	if !(v.Num >= minStamp && v.Num <= maxStamp) {
		return time.Time{}, fmt.Errorf("timestamp %v is out of range", v.Num)
	}
	return time.Unix(int64(math.Floor(v.Num)), 0), nil
}

func stamp(t time.Time) Value { return Value{Kind: KindNumber, Num: float64(t.Unix())} }

// timeWord builds a word that turns one timestamp into a value.
func timeWord(effect, summary string, f func(time.Time) Value) nativeWord {
	return nativeWord{effect, summary, "n", func(a []Value) (Value, error) {
		t, err := toTime(a[0])
		if err != nil {
			return Value{}, err
		}
		return f(t), nil
	}}
}

// civilDay counts whole calendar days, unaffected by daylight saving time.
func civilDay(t time.Time) int64 {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400
}

var timeWords = map[string]nativeWord{
	"now": {"( -- t )", "Current time in seconds", "", func([]Value) (Value, error) {
		return stamp(clock()), nil
	}},
	"today": {"( -- t )", "Start of the current day", "", func([]Value) (Value, error) {
		y, m, d := clock().Date()
		return stamp(time.Date(y, m, d, 0, 0, 0, 0, time.Local)), nil
	}},
	"year":    timeWord("( t -- n )", "Year", func(t time.Time) Value { return num(t.Year()) }),
	"month":   timeWord("( t -- n )", "Month, 1 to 12", func(t time.Time) Value { return num(int(t.Month())) }),
	"day":     timeWord("( t -- n )", "Day of the month", func(t time.Time) Value { return num(t.Day()) }),
	"hour":    timeWord("( t -- n )", "Hour, 0 to 23", func(t time.Time) Value { return num(t.Hour()) }),
	"minute":  timeWord("( t -- n )", "Minute", func(t time.Time) Value { return num(t.Minute()) }),
	"second":  timeWord("( t -- n )", "Second", func(t time.Time) Value { return num(t.Second()) }),
	"weekday": timeWord("( t -- s )", "Name of the day", func(t time.Time) Value { return str(t.Weekday().String()) }),
	"date":    timeWord("( t -- s )", "Format as YYYY-MM-DD", func(t time.Time) Value { return str(t.Format(time.DateOnly)) }),
	"time":    timeWord("( t -- s )", "Format as HH:MM:SS", func(t time.Time) Value { return str(t.Format(time.TimeOnly)) }),
	"datetime": timeWord("( t -- s )", "Format as YYYY-MM-DD HH:MM:SS", func(t time.Time) Value {
		return str(t.Format(time.DateTime))
	}),
	">date": {"( s -- t )", "Parse YYYY-MM-DD [HH:MM[:SS]]", "s", func(a []Value) (Value, error) {
		for _, layout := range []string{time.DateOnly, "2006-01-02 15:04", time.DateTime} {
			if t, err := time.ParseInLocation(layout, a[0].Str, time.Local); err == nil {
				return stamp(t), nil
			}
		}
		return Value{}, fmt.Errorf("%q is not a date (use YYYY-MM-DD [HH:MM[:SS]])", a[0].Str)
	}},
	"add-days": {"( t n -- t' )", "Move by n calendar days", "nn", func(a []Value) (Value, error) {
		t, err := toTime(a[0])
		if err != nil {
			return Value{}, err
		}
		n := a[1].Num
		if n != math.Trunc(n) || !(math.Abs(n) <= 4_000_000) {
			return Value{}, fmt.Errorf("add-days needs a whole number of days")
		}
		res := stamp(t.AddDate(0, 0, int(n)))
		_, err = toTime(res)
		return res, err
	}},
	"days-between": {"( t1 t2 -- n )", "Calendar days from t1 to t2", "nn", func(a []Value) (Value, error) {
		from, err := toTime(a[0])
		if err != nil {
			return Value{}, err
		}
		to, err := toTime(a[1])
		if err != nil {
			return Value{}, err
		}
		return num(int(civilDay(to) - civilDay(from))), nil
	}},
}

func init() { register("Time", timeWords) }
