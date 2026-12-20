package stdlib

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

// Reproduction from issue #9: returning a validation error is pure.
//
//purity:pure
func Validate(n int) error { // want Validate:"pure 0 2"
	if n < 0 {
		return errors.New("negative")
	}
	return nil
}

// Reproduction from issue #9: the cloned map and writes into it are local, so
// only the nondeterministic map range remains impure.
//
//purity:pure
func Scale(m map[string]int, k int) map[string]int { // want `^function Scale is impure: RMapRange at [0-9]+:[0-9]+$` Scale:"impure 0 2"
	ret := maps.Clone(m)
	for key, v := range ret {
		ret[key] = v * k
	}
	return ret
}

//purity:pure
func Format(x int) (string, error) { // want Format:"pure 0 2"
	return fmt.Sprintf("%d", x) + fmt.Sprint(x) + fmt.Sprintln(x), fmt.Errorf("bad: %d", x)
}

//purity:pure
func CloneAndScale(xs []int) []int { // want CloneAndScale:"pure 0 2"
	out := slices.Clone(xs)
	for i := range out {
		out[i] *= 2
	}
	return out
}

//purity:pure
func SortedKeys(m map[string]int) []string { // want SortedKeys:"pure 0 2"
	return slices.Sorted(maps.Keys(m))
}

//purity:pure
func SortLocal(xs []int) []int { // want SortLocal:"pure 0 2"
	out := slices.Clone(xs)
	slices.Sort(out)
	return out
}

//purity:pure
func SortParam(xs []int) { // want `function SortParam is impure: RCallsImpure \(slices\.Sort\)` SortParam:"impure 0 2"
	slices.Sort(xs)
}

//purity:pure
func AsLocal(err error) bool { // want AsLocal:"pure 0 2"
	var target *MyError
	return errors.As(err, &target)
}

type MyError struct{}

func (*MyError) Error() string { return "my error" }

//purity:pure
func AsParam(err error, target any) bool { // want `function AsParam is impure: RCallsImpure \(errors\.As\)` AsParam:"impure 0 2"
	return errors.As(err, target)
}
