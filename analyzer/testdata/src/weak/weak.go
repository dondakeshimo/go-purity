package weak

//purity:pure
func Sum(s []int) int { // want Sum:"pure 0 false 3"
	sum := 0
	for _, v := range s {
		sum += v
	}
	return sum
}
