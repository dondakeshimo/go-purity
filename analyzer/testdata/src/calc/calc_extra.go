package calc

// Mul shows that the package-wide directive covers every file in the package.
func Mul(x, y int) int { // want Mul:"pure 0 2"
	return x * y
}
