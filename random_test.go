package main

import "testing"

func TestRandomWords(t *testing.T) {
	vm := newTestVM(t)
	seen := map[float64]bool{}
	for range [500]struct{}{} {
		if err := vm.Run(`clear rnd 1 6 rnd-int`); err != nil {
			t.Fatal(err)
		}
		x, n := vm.Stack[0].Num, vm.Stack[1].Num
		if x < 0 || x >= 1 || n < 1 || n > 6 || n != float64(int(n)) {
			t.Fatal("out of range:", x, n)
		}
		seen[n] = true
	}
	if len(seen) != 6 {
		t.Fatal("not every die face appeared:", seen)
	}
	for _, in := range []string{`6 1 rnd-int`, `1.5 3 rnd-int`} {
		if vm.Run(in) == nil {
			t.Error(in, "expected an error")
		}
	}
}
