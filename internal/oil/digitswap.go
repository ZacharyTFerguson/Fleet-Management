package oil

import "strconv"

// digitSwapCandidates returns odometer values from swapping two digits.
// Repair is only applied when the punch is flagged and the result lands in-band — fat-fingers, not a search of all numbers.
func digitSwapCandidates(odo int) []int {
	if odo < 0 {
		return nil
	}
	s := strconv.Itoa(odo)
	seen := map[int]struct{}{odo: {}}
	var out []int
	b := []byte(s)
	for i := 0; i < len(b); i++ {
		for j := i + 1; j < len(b); j++ {
			if b[i] == b[j] {
				continue
			}
			b[i], b[j] = b[j], b[i]
			n, err := strconv.Atoi(string(b))
			b[i], b[j] = b[j], b[i]
			if err != nil {
				continue
			}
			if _, ok := seen[n]; ok {
				continue
			}
			seen[n] = struct{}{}
			out = append(out, n)
		}
	}
	return out
}

// repairDigitSwap returns a swapped odo in band when the punch is flagged. Unflagged rows are never repaired.
// Several swaps can sit in a wide 90mph band; pick the closest to the prior trusted odo so a
// leading-digit permutation cannot become Last Reading.
func repairDigitSwap(odo int, flagged bool, band Band) (int, bool) {
	if !flagged {
		return odo, false
	}
	if band.Contains(odo) {
		return odo, false
	}
	best := 0
	found := false
	bestDist := 0
	for _, cand := range digitSwapCandidates(odo) {
		if !band.Contains(cand) {
			continue
		}
		dist := cand - band.Low
		if dist < 0 {
			dist = -dist
		}
		if !found || dist < bestDist {
			best = cand
			bestDist = dist
			found = true
		}
	}
	if found {
		return best, true
	}
	return odo, false
}
