package indirect

import "fmt"

//purity:pure if=f
func ApplyAll(xs []int, f func(int) int) []int { // want ApplyAll:"pure 0 3 false \\[1\\]"
	out := make([]int, len(xs))
	for i, x := range xs {
		out[i] = f(x)
	}
	return out
}

//purity:pure
func Double(x int) int { // want Double:"pure 0 3 false \\[\\]"
	return x * 2
}

func impureCallback(x int) int {
	fmt.Println(x)
	return x
}

//purity:pure
func CallApplyPure(xs []int) []int { // want CallApplyPure:"pure 0 3 false \\[\\]"
	return ApplyAll(xs, Double)
}

//purity:pure
func CallApplyClosure(xs []int) []int { // want CallApplyClosure:"pure 0 3 false \\[\\]"
	k := 2
	return ApplyAll(xs, func(x int) int { return x * k })
}

//purity:pure
func CallApplyImpure(xs []int) []int { // want `function CallApplyImpure is impure: RCallsImpure` CallApplyImpure:"impure 0 3 false \\[\\]"
	return ApplyAll(xs, impureCallback)
}

//purity:pure
func CallApplyParam(xs []int, f func(int) int) []int { // want `function CallApplyParam is unknown \(not provably pure\): RIndirectCall` CallApplyParam:"unknown 0 3 false \\[\\]"
	return ApplyAll(xs, f)
}

//purity:pure if=f
func Forward(xs []int, f func(int) int) []int { // want Forward:"pure 0 3 false \\[1\\]"
	return ApplyAll(xs, f)
}

//purity:pure
func CallApplyCapture(xs []int, ys []int) []int { // want `function CallApplyCapture is unknown \(not provably pure\): RIndirectCall` CallApplyCapture:"unknown 0 3 false \\[\\]"
	return ApplyAll(xs, func(x int) int { return x + len(ys) })
}

//purity:pure if=f
func Invoke(x int, f func(int) int) int { // want Invoke:"pure 0 3 false \\[1\\]"
	return f(x)
}

//purity:sealed
type Shape interface {
	Area() int
}

type Square struct{ s int }

//purity:pure
func (q Square) Area() int { // want Area:"pure 0 3 false \\[\\]"
	return q.s * q.s
}

//purity:pure
func TotalArea(shapes []Shape) int { // want TotalArea:"pure 0 3 false \\[\\]"
	t := 0
	for _, s := range shapes {
		t += s.Area()
	}
	return t
}

type ClosedShape interface {
	area() int
}

type Closed struct{ s int }

//purity:pure
func (c Closed) area() int { // want area:"pure 0 3 false \\[\\]"
	return c.s * c.s
}

//purity:pure
func TotalClosedArea(shapes []ClosedShape) int { // want TotalClosedArea:"pure 0 3 false \\[\\]"
	t := 0
	for _, s := range shapes {
		t += s.area()
	}
	return t
}

type OpenShape interface {
	Area() int
}

//purity:pure
func TotalOpenArea(shapes []OpenShape) int { // want `function TotalOpenArea is unknown \(not provably pure\): RIndirectCall` TotalOpenArea:"unknown 0 3 false \\[\\]"
	t := 0
	for _, s := range shapes {
		t += s.Area()
	}
	return t
}

type BadShape interface {
	bad() int
}

type Bad struct{}

func (Bad) bad() int {
	fmt.Println("x")
	return 1
}

//purity:pure
func TotalBad(shapes []BadShape) int { // want `function TotalBad is impure: RCallsImpure \(bad\)` TotalBad:"impure 0 3 false \\[\\]"
	return shapes[0].bad()
}
