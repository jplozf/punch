package main

import (
	"fmt"
	"math"
	"math/rand" // the global source is seeded randomly since Go 1.20
)

var randomWords = map[string]nativeWord{
	"rnd": {"( -- x )", "Random number, 0 <= x < 1", "", func([]Value) (Value, error) {
		return Value{Kind: KindNumber, Num: rand.Float64()}, nil
	}},
	"rnd-int": {"( a b -- n )", "Random integer from a to b, both included", "nn", func(a []Value) (Value, error) {
		lo, hi := a[0].Num, a[1].Num
		for _, v := range []float64{lo, hi} {
			if v != math.Trunc(v) || !(math.Abs(v) <= 1<<52) {
				return Value{}, fmt.Errorf("rnd-int needs whole numbers, got %v", v)
			}
		}
		if lo > hi {
			return Value{}, fmt.Errorf("rnd-int needs a <= b")
		}
		return Value{Kind: KindNumber, Num: lo + float64(rand.Int63n(int64(hi-lo)+1))}, nil
	}},
}

func init() { register("Math", randomWords) }
