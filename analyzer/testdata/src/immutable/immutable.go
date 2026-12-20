package immutable

type Point struct{ x int }

// Origin is never reassigned; it is used like a constant.
//
//purity:const
var Origin = Point{} // want Origin:"1"

// Sum is the reproduction from issue #10.
//
//purity:pure
func Sum(ps []Point) Point { // want Sum:"pure 0 2"
	total := Origin
	for _, p := range ps {
		total = Point{total.x + p.x}
	}
	return total
}

// The directive on a var block applies to every spec.
//
//purity:const
var (
	OriginZero = Point{}  // want OriginZero:"1"
	OriginOne  = Point{1} // want OriginOne:"1"
)

//purity:pure
func ReadsBlock() int { // want ReadsBlock:"pure 0 2"
	return OriginZero.x + OriginOne.x
}

// Initialization writes are allowed; the variable is immutable after init.
//
//purity:const
var Initialized = Point{} // want Initialized:"1"

func init() {
	Initialized = Point{2}
}

//purity:pure
func ReadsInitialized() int { // want ReadsInitialized:"pure 0 2"
	return Initialized.x
}

// A pointer value read from an immutable global is pure; reading through the
// pointer is not.
//
//purity:const
var Sentinel = &Point{1} // want Sentinel:"1"

//purity:pure
func SameSentinel(p *Point) bool { // want SameSentinel:"pure 0 2"
	return p == Sentinel
}

//purity:pure
func SentinelX() int { // want `function SentinelX is impure: RReadGlobal` SentinelX:"impure 0 2"
	return Sentinel.x
}

//purity:const
var Written = Point{} // want `variable Written is declared //purity:const but is written at`

func writeWritten() {
	Written = Point{3}
}

// An invalid //purity:const declaration is not treated as immutable.
//
//purity:pure
func ReadsWritten() Point { // want `function ReadsWritten is impure: RReadGlobal` ReadsWritten:"impure 0 2"
	return Written
}

//purity:const
var Addressed = Point{} // want `variable Addressed is declared //purity:const but its address is taken at`

func addressAddressed() *Point {
	return &Addressed
}

func (*Point) pointerMethod() {}

// A pointer receiver method call implicitly takes the variable's address.
//
//purity:const
var Receiver = Point{} // want `variable Receiver is declared //purity:const but its address is taken at`

func callPointerMethod() {
	Receiver.pointerMethod()
}
