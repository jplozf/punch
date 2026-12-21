package main

import (
	"fmt"
	"math"
	"math/big"
	"math/rand"
	"strconv"
	"strings"
	"testing"
)

func unitsVM(t *testing.T) *VM {
	t.Helper()
	vm := newTestVM(t)
	if err := vm.EvalFile("units.rpn"); err != nil {
		t.Fatal(err)
	}
	return vm
}

func top(vm *VM, n int) float64 { return vm.Stack[len(vm.Stack)-n].Num }

func TestConvertKnownValues(t *testing.T) {
	vm := unitsVM(t)
	for _, c := range []struct {
		v        float64
		from, to string
		want     float64
	}{
		{1, "mi", "m", 1609.344}, {1, "ft", "in", 12}, {100, "cm", "m", 1}, {1, "nmi", "m", 1852}, {1, "au", "km", 149597870.7},
		{1, "ly", "m", 9460730472580800}, {1, "pc", "au", 206264.80624709636}, {1, "pc", "ly", 3.2615637771674},
		{180, "deg", "rad", math.Pi}, {1, "turn", "deg", 360}, {90, "deg", "grad", 100}, {1, "deg", "arcsec", 3600},
		{1, "°", "'", 60}, {1, "'", "\"", 60},
		{1, "deg", "arcmin", 60}, {60, "arcmin", "deg", 1}, {1, "arcmin", "arcsec", 60}, {3600, "arcsec", "deg", 1}, {1, "grad", "deg", 0.9},
		{1, "turn", "rad", 2 * math.Pi}, {1000, "mas", "arcsec", 1},
		// a small difference of two large numbers: the noise is relative to 273, not to 0.01
		{273.16, "K", "C", 0.01}, {0.01, "C", "K", 273.16}, {-273.15, "C", "K", 0}, {212, "F", "C", 100}, {-459.67, "F", "K", 0}, {1, "rad", "mas", 206264806.24709636},
		{100, "C", "F", 212}, {0, "C", "K", 273.15}, {-40, "C", "F", -40}, {32, "F", "C", 0}, {0, "K", "C", -273.15},
		{98.6, "F", "C", 37}, {491.67, "R", "K", 273.15}, {0, "degC", "degF", 32},
		{1, "lb", "kg", 0.45359237}, {16, "oz", "lb", 1}, {1, "t", "kg", 1000},
		{1, "h", "s", 3600}, {1, "d", "min", 1440}, {1, "yr", "d", 365.25}, {1, "wk", "h", 168},
		{1, "ac", "m2", 4046.8564224}, {1, "ha", "m2", 10000}, {1, "km2", "ha", 100},
		{1, "gal", "L", 3.785411784}, {1, "L", "mL", 1000}, {1, "igal", "L", 4.54609}, {1, "cup", "floz", 8}, {3, "tsp", "tbsp", 1},
		{60, "mph", "km/h", 96.56064}, {1, "kn", "km/h", 1.852}, {36, "km/h", "m/s", 10},
		{1, "atm", "hPa", 1013.25}, {760, "torr", "atm", 1}, {1, "bar", "kPa", 100}, {1, "atm", "psi", 14.695948775513449},
		{1, "kWh", "MJ", 3.6}, {1, "kcal", "J", 4184}, {1, "Wh", "J", 3600},
		{1, "hp", "W", 745.6998715822702}, {1, "kW", "W", 1000},
		{1, "kgf", "N", 9.80665}, {60, "rpm", "Hz", 1},
		{1, "GiB", "B", 1073741824}, {8, "bit", "B", 1}, {1, "MB", "kB", 1000}, {1, "TiB", "GiB", 1024},
	} {
		vm.Run("clear")
		if err := vm.Run(fmt.Sprintf("%v %q %q convert", c.v, c.from, c.to)); err != nil {
			t.Errorf("%v %s -> %s: %v", c.v, c.from, c.to, err)
			continue
		}
		if got := top(vm, 1); math.Abs(got-c.want) > 1e-12*math.Max(math.Abs(c.want), 1e-300) {
			t.Errorf("%v %s -> %s: got %v, want %v", c.v, c.from, c.to, got, c.want)
		}
	}
	// Floating-point noise is wiped out, so the results look the way people expect.
	vm.Run("clear")
	vm.Run(`100 "C" "F" convert 37 "C" "F" convert 0.1 "m" "cm" convert 3 "ft" "in" convert`)
	if got := inline(vm); got != "stack: [ 212 98.6 10 36 ]" {
		t.Errorf("clean results: %s", got)
	}
}

func TestConvertRoundTrips(t *testing.T) {
	vm := unitsVM(t)
	rng := rand.New(rand.NewSource(5))
	kinds := map[string][]string{}
	for _, name := range func() []string {
		vm.Run("clear u.units keys")
		var names []string
		for _, k := range vm.Stack[0].Items {
			names = append(names, k.Str)
		}
		return names
	}() {
		vm.Run(fmt.Sprintf("clear u.units %q dget 0 get", name))
		kind := vm.Stack[0].Str
		kinds[kind] = append(kinds[kind], name)
	}
	if len(kinds) != 14 {
		t.Fatalf("%d kinds of unit: %v", len(kinds), kinds)
	}
	for kind, names := range kinds {
		for i := 0; i < 40; i++ {
			a, b := names[rng.Intn(len(names))], names[rng.Intn(len(names))]
			v := math.Round(rng.Float64()*2e6-1e6) / 100
			if kind != "temperature" && v < 0 {
				v = -v
			}
			vm.Run("clear")
			if err := vm.Run(fmt.Sprintf("%v %q %q convert %q %q convert", v, a, b, b, a)); err != nil {
				t.Fatalf("%s %s %s: %v", kind, a, b, err)
			}
			// 14 significant digits twice over: agreement to about 1e-13 of the larger of the two sizes
			if got := top(vm, 1); math.Abs(got-v) > 1e-12*math.Max(math.Abs(v), 1) {
				t.Errorf("%v %s -> %s -> %s gave %v", v, a, b, a, got)
			}
		}
	}
}

func TestConvertErrors(t *testing.T) {
	vm := unitsVM(t)
	for in, want := range map[string]string{
		`1 "furlong" "m" convert`: "unknown unit: furlong",
		`1 "m" "parsnip" convert`: "unknown unit: parsnip",
		`1 "KM" "m" convert`:      "unknown unit: KM", // names are case sensitive
		`1 "m" "kg" convert`:      "cannot convert length to mass",
		`1 "C" "m" convert`:       "cannot convert temperature to length",
		`1 "deg" "h" convert`:     "cannot convert angle to time",
	} {
		vm.Run("clear 7")
		if err := vm.Run(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", in, err, want)
		}
		if inline(vm) != "stack: [ 7 ]" {
			t.Errorf("%s did not roll back: %s", in, inline(vm))
		}
	}
	for in, code := range map[string]int{`"x" "m" "km" convert`: 3, `1 1 "km" convert`: 3, `1 "m" convert`: 2} {
		if err := vm.Run(in); err == nil {
			t.Errorf("%s: expected an error (E%04d)", in, code)
		}
	}
	// units lists every kind, and every unit of the table appears once.
	out := captureOutput(t, func() { _ = vm.Run(`units`) })
	for _, kind := range []string{"angle:", "length:", "mass:", "time:", "area:", "volume:", "speed:", "pressure:", "energy:", "power:", "force:", "frequency:", "data:", "temperature:"} {
		if !strings.Contains(out, kind) {
			t.Errorf("units lacks %s", kind)
		}
	}
	if !strings.Contains(out, "angle: \" ' arcmin") || !strings.Contains(out, "temperature: C F K R degC degF") {
		t.Errorf("units output:\n%s", out)
	}
}

// exactSplit is the reference: seconds counted in units of 1/scale, using exact rationals.
func exactSplit(deg *big.Rat, scale int64) (d, m int64, s *big.Rat) {
	abs := new(big.Rat).Abs(deg)
	total := new(big.Rat).Mul(abs, big.NewRat(3600*scale, 1))
	total.Add(total, big.NewRat(1, 2))
	n := new(big.Int).Div(total.Num(), total.Denom()) // floor: round half up
	perHour, perMin := big.NewInt(3600*scale), big.NewInt(60*scale)
	dd, rem := new(big.Int).DivMod(n, perHour, new(big.Int))
	mm, ss := new(big.Int).DivMod(rem, perMin, new(big.Int))
	return dd.Int64(), mm.Int64(), new(big.Rat).SetFrac(ss, big.NewInt(scale))
}

func TestDegreesToDMSExact(t *testing.T) {
	vm := unitsVM(t)
	rng := rand.New(rand.NewSource(9))
	for i := 0; i < 600; i++ {
		// degrees with up to 6 decimals: an exact decimal, so a reference that cannot be wrong
		j := rng.Int63n(720_000_000) - 360_000_000
		text := strconv.FormatFloat(float64(j)/1e6, 'f', 6, 64)
		deg, _ := new(big.Rat).SetString(text)
		d, m, s := exactSplit(deg, 1_000_000_000)
		vm.Run("clear")
		if err := vm.Run(text + " deg>dms"); err != nil {
			t.Fatal(text, err)
		}
		gd, gm, gs := top(vm, 3), top(vm, 2), top(vm, 1)
		sf, _ := s.Float64()
		neg := deg.Sign() < 0
		wantD, wantM, wantS := float64(d), float64(m), sf
		// the sign goes on the first part that is not zero
		switch {
		case !neg:
		case d != 0:
			wantD = -wantD
		case m != 0:
			wantM = -wantM
		default:
			wantS = -wantS
		}
		if gd != wantD || gm != wantM || gs != wantS {
			t.Fatalf("%s deg>dms: got %v %v %v, want %v %v %v", text, gd, gm, gs, wantD, wantM, wantS)
		}
		if math.Abs(gm) >= 60 || math.Abs(gs) >= 60 {
			t.Fatalf("%s: minutes or seconds out of range: %v %v", text, gm, gs)
		}
		// and back
		if err := vm.Run("dms>deg"); err != nil {
			t.Fatal(err)
		}
		if want, _ := deg.Float64(); math.Abs(top(vm, 1)-want) > 1e-12 {
			t.Fatalf("%s: round trip gave %v", text, top(vm, 1))
		}
	}
}

func TestSexagesimalCases(t *testing.T) {
	vm := unitsVM(t)
	for in, want := range map[string]string{
		`0 deg>dms`:                 `stack: [ 0 0 0 ]`,
		`10.5 deg>dms`:              `stack: [ 10 30 0 ]`,
		`12.5822 deg>dms`:           `stack: [ 12 34 55.92 ]`,
		`-12.5822 deg>dms`:          `stack: [ -12 34 55.92 ]`,
		`-0.5 deg>dms`:              `stack: [ 0 -30 0 ]`,
		`-0.0001 deg>dms`:           `stack: [ 0 0 -0.36 ]`,
		`33.3 deg>dms`:              `stack: [ 33 18 0 ]`,
		`359.9999999999999 deg>dms`: `stack: [ 360 0 0 ]`,            // a tenth of a nanosecond short of 360: rounds up through the seconds and minutes
		`359.9999999999 deg>dms`:    `stack: [ 359 59 59.99999964 ]`, // 0.36 microseconds short: no carry
		`0.9999999999999 deg>dms`:   `stack: [ 1 0 0 ]`,
		`12 34 55.92 dms>deg`:       `stack: [ 12.5822 ]`,
		`-12 34 55.92 dms>deg`:      `stack: [ -12.5822 ]`,
		`0 -30 0 dms>deg`:           `stack: [ -0.5 ]`,
		`0 0 -36 dms>deg`:           `stack: [ -0.01 ]`,
		`-12 -34 -55.92 dms>deg`:    `stack: [ -12.5822 ]`,
		`12 90 0 dms>deg`:           `stack: [ 13.5 ]`, // minutes may exceed 59 on the way in
		`5 30 0 hms>h`:              `stack: [ 5.5 ]`,
		`5.5 h>hms`:                 `stack: [ 5 30 0 ]`,
		`18.6 h>deg`:                `stack: [ 279 ]`,
		`279 deg>h`:                 `stack: [ 18.6 ]`,
		`12.5822 2 deg>dms$`:        `stack: [ "12°34'55.92\"" ]`,
		`-12.5822 2 deg>dms$`:       `stack: [ "-12°34'55.92\"" ]`,
		`5.5 0 deg>dms$`:            `stack: [ "5°30'00\"" ]`,
		`5.08333 3 deg>dms$`:        `stack: [ "5°04'59.988\"" ]`,
		`5.0833333 3 deg>dms$`:      `stack: [ "5°05'00.000\"" ]`, // 59.99988 seconds rounds up to the minute
		`5.08333333333 2 deg>dms$`:  `stack: [ "5°05'00.00\"" ]`,  // 59.99999 seconds rounds up into the minute
		`0.00001 2 deg>dms$`:        `stack: [ "0°00'00.04\"" ]`,
		`-0.000001 2 deg>dms$`:      `stack: [ "0°00'00.00\"" ]`, // no minus sign on a zero
		`18.6 1 h>hms$`:             `stack: [ "18h36m00.0s" ]`,
		`0.5 0 h>hms$`:              `stack: [ "0h30m00s" ]`,
		`100.5 0 deg>dms$`:          `stack: [ "100°30'00\"" ]`,
	} {
		vm.Run("clear")
		if err := vm.Run(in); err != nil {
			t.Errorf("%s: %v", in, err)
		} else if got := inline(vm); got != want {
			t.Errorf("%s:\n got %s\nwant %s", in, got, want)
		}
	}
	for _, bad := range []string{`1 10 deg>dms$`, `1 -1 deg>dms$`, `1 1.5 deg>dms$`, `"x" 2 deg>dms$`, `deg>dms`, `1 2 dms>deg`} {
		vm.Run("clear")
		if err := vm.Run(bad); err == nil {
			t.Errorf("%s: expected an error", bad)
		}
	}
}

// The text of deg>dms$ against the exact rational reference.
func TestDMSText(t *testing.T) {
	vm := unitsVM(t)
	rng := rand.New(rand.NewSource(21))
	checked := 0
	for i := 0; i < 800; i++ {
		n := rng.Intn(5)
		j := rng.Int63n(720_000_00) - 360_000_00
		text := strconv.FormatFloat(float64(j)/1e5, 'f', 5, 64) // 5 decimals of a degree
		deg, _ := new(big.Rat).SetString(text)
		// Skip exact ties (x.5 at the last place), where "round half up" is decided by float noise.
		scaled := new(big.Rat).Mul(new(big.Rat).Abs(deg), big.NewRat(3600*int64(math.Pow10(n)), 1))
		if new(big.Rat).Sub(scaled, new(big.Rat).SetInt(new(big.Int).Div(scaled.Num(), scaled.Denom()))).Cmp(big.NewRat(1, 2)) == 0 {
			continue
		}
		d, m, s := exactSplit(deg, int64(math.Pow10(n)))
		sign := ""
		if deg.Sign() < 0 && (d != 0 || m != 0 || s.Sign() != 0) {
			sign = "-"
		}
		secs := s.FloatString(n)
		if s.Cmp(big.NewRat(10, 1)) < 0 {
			secs = "0" + secs
		}
		want := fmt.Sprintf("%s%d°%02d'%s\"", sign, d, m, secs)
		vm.Run("clear")
		if err := vm.Run(fmt.Sprintf("%s %d deg>dms$", text, n)); err != nil {
			t.Fatal(text, n, err)
		}
		if got := vm.Stack[0].Str; got != want {
			t.Fatalf("%s %d deg>dms$: got %q, want %q", text, n, got, want)
		}
		checked++
	}
	if checked < 700 {
		t.Errorf("only %d cases checked", checked)
	}
}

func TestParsingSexagesimalText(t *testing.T) {
	vm := unitsVM(t)
	for text, want := range map[string]float64{
		`12°34'55.92"`: 12.5822, `12d34m55.92s`: 12.5822, `12h34m55.92s`: 12.5822, `12:34:55.92`: 12.5822, `12 34 55.92`: 12.5822,
		`12º34′55.92″`: 12.5822, `  12 : 34 : 55.92  `: 12.5822, `12:30`: 12.5, `12°30'`: 12.5, `12.5`: 12.5, `12.5°`: 12.5, `7`: 7,
		`-12°34'55.92"`: -12.5822, `-0:30`: -0.5, `-0°30'`: -0.5, `-0.5`: -0.5, `+5:30`: 5.5, `0:0:36`: 0.01, `-0:0:36`: -0.01,
		`0`: 0, `5h`: 5, `1:60`: 2, `100°`: 100,
	} {
		vm.Run("clear")
		if err := vm.Run(fmt.Sprintf("%q dms$>deg %q hms$>h", text, text)); err != nil {
			t.Errorf("%q: %v", text, err)
			continue
		}
		if math.Abs(top(vm, 1)-want) > 1e-12 || math.Abs(top(vm, 2)-want) > 1e-12 {
			t.Errorf("%q: got %v and %v, want %v", text, top(vm, 2), top(vm, 1), want)
		}
	}
	for _, bad := range []string{``, `   `, `abc`, `-`, `1 2 3 4`, `12°abc`, `::`} {
		vm.Run("clear")
		if err := vm.Run(fmt.Sprintf("%q dms$>deg", bad)); err == nil {
			t.Errorf("%q: expected an error", bad)
		}
	}
	// What deg>dms$ writes, dms$>deg reads, to the precision written.
	rng := rand.New(rand.NewSource(2))
	for i := 0; i < 200; i++ {
		x := math.Round((rng.Float64()*720-360)*1e6) / 1e6
		vm.Run("clear")
		if err := vm.Run(fmt.Sprintf("%v 4 deg>dms$ dms$>deg", x)); err != nil {
			t.Fatal(x, err)
		}
		if math.Abs(top(vm, 1)-x) > 0.5e-4/3600+1e-12 {
			t.Fatalf("%v came back as %v", x, top(vm, 1))
		}
	}
}

func TestUnitsLibraryTidiness(t *testing.T) {
	vm := unitsVM(t)
	vm.Run(`12.5 deg>dms dms>deg 3 2 deg>dms$ "12:30" dms$>deg 100 "C" "F" convert`)
	vm.Run(`1 "xx" "m" convert`)
	vm.Run(`"abc" dms$>deg`)
	for name, v := range vm.Env {
		if strings.HasPrefix(name, "u.") && v.Kind != KindBlock && name != "u.units" {
			t.Errorf("temporary variable %s was left behind", name)
		}
	}
	if n := len(vm.Env["u.units"].Entries); n < 120 {
		t.Errorf("the table has only %d units", n)
	}
}
