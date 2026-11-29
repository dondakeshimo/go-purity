package strict

//purity:pure
func Sum(s []int) int { // want `function Sum is impure: RReadParam$`
	sum := 0
	for _, v := range s {
		sum += v
	}
	return sum
}
