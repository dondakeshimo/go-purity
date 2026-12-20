package calcwithtest

import "fmt"

// impureHelper is in a _test.go file and must not be checked implicitly.
func impureHelper() {
	fmt.Println("helper")
}

// pureHelper is also excluded from implicit checking and publishes no fact.
func pureHelper(x int) int {
	return x + 1
}
