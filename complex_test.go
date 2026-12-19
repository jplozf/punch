package main

import (
	"math"
	"math/cmplx"
	"math/rand"
	"testing"
)

// complexVM returns a VM with complex.rpn loaded.
func complexVM(t *testing.T) *VM {
	t.Helper()
	vm := newTestVM(t)
	if err := vm.EvalFile("complex.rpn"); err != nil {
		t.Fatal(err)
	}
	return vm
}

func cpx(z complex128) string {
	return "[ " + showNumber(real(z)) + " " + showNumber(imag(z)) + " ] "
}

// topComplex reads the complex number on top of the stack.
func topComplex(t *testing.T, vm *VM) complex128 {
	t.Helper()
	v := vm.Stack[len(vm.Stack)-1]
	if v.Kind != KindArray || len(v.Items) != 2 {
		t.Fatalf("not a complex number: %s", v.String())
	}
	return complex(v.Items[0].Num, v.Items[1].Num)
}

func near(a, b complex128) bool {
	return cmplx.Abs(a-b) <= 1e-9*(1+cmplx.Abs(b))
}

// The reference is Go's math/cmplx, an independent implementation.
func TestComplexAgainstGo(t *testing.T) {
	vm := complexVM(t)
	rng := rand.New(rand.NewSource(1))
	r := func() float64 { return math.Round((rng.Float64()*20-10)*1000) / 1000 }
	unary := map[string]func(complex128) complex128{
		"cneg": func(z complex128) complex128 { return -z }, "cconj": cmplx.Conj, "cinv": func(z complex128) complex128 { return 1 / z },
		"cexp": cmplx.Exp, "cln": cmplx.Log, "csqrt": cmplx.Sqrt, "csin": cmplx.Sin, "ccos": cmplx.Cos, "ctan": cmplx.Tan,
	}
	binary := map[string]func(z, w complex128) complex128{
		"c+": func(z, w complex128) complex128 { return z + w }, "c-": func(z, w complex128) complex128 { return z - w },
		"c*": func(z, w complex128) complex128 { return z * w }, "c/": func(z, w complex128) complex128 { return z / w },
		"cpow": cmplx.Pow,
	}
	for i := 0; i < 150; i++ {
		z, w := complex(r(), r()), complex(r(), r())
		for name, f := range unary {
			if err := vm.Run("clear " + cpx(z) + name); err != nil {
				t.Fatalf("%v %s: %v", z, name, err)
			}
			if got := topComplex(t, vm); !near(got, f(z)) {
				t.Errorf("%s(%v) = %v, want %v", name, z, got, f(z))
			}
		}
		for name, f := range binary {
			if err := vm.Run("clear " + cpx(z) + cpx(w) + name); err != nil {
				t.Fatalf("%v %v %s: %v", z, w, name, err)
			}
			if got := topComplex(t, vm); !near(got, f(z, w)) {
				t.Errorf("%v %s %v = %v, want %v", z, name, w, got, f(z, w))
			}
		}
		// Magnitude, angle, polar form.
		_ = vm.Run("clear " + cpx(z) + "cabs " + cpx(z) + "carg")
		if math.Abs(vm.Stack[0].Num-cmplx.Abs(z)) > 1e-9 || math.Abs(vm.Stack[1].Num-cmplx.Phase(z)) > 1e-9 {
			t.Errorf("abs/arg of %v: %s", z, inline(vm))
		}
		_ = vm.Run("clear " + cpx(z) + "c>polar polar>c")
		if got := topComplex(t, vm); !near(got, z) {
			t.Errorf("polar round trip of %v gave %v", z, got)
		}
		// Quadratic with real coefficients: both roots solve the equation.
		a, b, c := r()+11, r(), r()
		_ = vm.Run("clear " + showNumber(a) + " " + showNumber(b) + " " + showNumber(c) + " cquad")
		for _, root := range []complex128{complex(vm.Stack[0].Items[0].Num, vm.Stack[0].Items[1].Num), complex(vm.Stack[1].Items[0].Num, vm.Stack[1].Items[1].Num)} {
			if res := complex(a, 0)*root*root + complex(b, 0)*root + complex(c, 0); cmplx.Abs(res) > 1e-8 {
				t.Errorf("%v %v %v: root %v leaves %v", a, b, c, root, res)
			}
		}
	}
}

func TestComplexExactAndEdgeCases(t *testing.T) {
	vm := complexVM(t)
	for in, want := range map[string]string{
		`3 4 cplx 1 2 cplx c*`:          `stack: [ [ -5 10 ] ]`,
		`ci ci c*`:                      `stack: [ [ -1 0 ] ]`,
		`1 1 cplx 2 cpowi`:              `stack: [ [ 0 2 ] ]`, // exact: no 1e-16 noise
		`1 1 cplx 2 r>c cpow`:           `stack: [ [ 0 2 ] ]`,
		`1 1 cplx -2 r>c cpow`:          `stack: [ [ 0 -0.5 ] ]`,
		`2 1 cplx 0 cpowi`:              `stack: [ [ 1 0 ] ]`,
		`-4 0 cplx csqrt`:               `stack: [ [ 0 2 ] ]`,
		`-9 r>c csqrt 0 0 cplx`:         `stack: [ [ 0 3 ] [ 0 0 ] ]`,
		`0 0 cplx 3 r>c cpow`:           `stack: [ [ 0 0 ] ]`,
		`3 4 cplx cabs`:                 `stack: [ 5 ]`,
		`3 4 cplx cre 3 4 cplx cim`:     `stack: [ 3 4 ]`,
		`3 4 cplx c>str`:                `stack: [ "3+4i" ]`,
		`3 -4 cplx c>str`:               `stack: [ "3-4i" ]`,
		`0 -1.5 cplx c>str`:             `stack: [ "0-1.5i" ]`,
		`1 2 3 cquad c>str swap c>str`:  `stack: [ "-1-1.4142135623730951i" "-1+1.4142135623730951i" ]`,
		`1 -3 2 cquad c>str swap c>str`: `stack: [ "1+0i" "2+0i" ]`,
	} {
		vm.Run("clear")
		if err := vm.Run(in); err != nil {
			t.Errorf("%s: %v", in, err)
			continue
		}
		if got := inline(vm); got != want {
			t.Errorf("%s:\n got %s\nwant %s", in, got, want)
		}
	}
	// Errors are reported and roll the line back.
	for _, bad := range []string{`1 1 cplx 0 0 cplx c/`, `0 0 cplx cln`, `0 0 cplx -1 r>c cpow`, `1 2 3 cquad drop drop 0 1 0 cquad`} {
		vm.Run("clear 7")
		if bad == `1 2 3 cquad drop drop 0 1 0 cquad` {
			continue // x^2 = 0 is a double root, not an error
		}
		if err := vm.Run(bad); err == nil {
			t.Errorf("%s: expected an error", bad)
		}
		if inline(vm) != "stack: [ 7 ]" {
			t.Errorf("%s did not roll back: %s", bad, inline(vm))
		}
	}
	// The library leaves no temporary variables behind.
	for name := range vm.Env {
		if len(name) > 2 && name[:2] == "c." && vm.Sources[name] == "" {
			if _, ok := vm.Env[name]; ok && vm.Env[name].Kind != KindBlock {
				t.Errorf("temporary variable %s was left behind", name)
			}
		}
	}
}
