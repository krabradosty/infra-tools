package telegram

import (
	"math"
	"strings"
)

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// converts []string to [][]rune
func convertStringSlice(strs []string) [][]rune {
	res := make([][]rune, 0, len(strs))
	for _, str := range strs {
		res = append(res, []rune(str))
	}
	return res
}

// converts [][]rune to []string
func convertRuneSliceSlice(runes [][]rune) []string {
	res := make([]string, 0, len(runes))
	for _, runesSlice := range runes {
		res = append(res, string(runesSlice))
	}
	return res
}

// trims suffix from []rune if present
func trimSuffix(runes []rune, suffix rune) []rune {
	if len(runes) == 0 {
		return runes
	}
	if runes[len(runes)-1] == suffix {
		return runes[:len(runes)-1]
	}
	return runes
}

// hardWrap simple function segmenting []rune into [][]rune where each []rune is of size chunkLen or less
func hardWrap(runes []rune, chunkLen int) [][]rune {
	segments := int(math.Ceil(float64(len(runes)) / float64(chunkLen)))
	res := make([][]rune, 0, segments)
	for x := 0; x < segments; x++ {
		res = append(res, runes[x*chunkLen:min((x+1)*chunkLen, len(runes))])
	}
	return res
}

// wrap function trying to wrap []rune into chunks (with max size of chunkLen) by splitting them by newlines where possible (otherwise resorting to hardWrap)
func wrap(runes []rune, chunkLen int) [][]rune {
	res := make([][]rune, 0)
	var current []rune
	lines := convertStringSlice(strings.Split(string(runes), "\n"))
	for _, line := range lines {
		switch {
		case len(line) >= chunkLen:
			{
				if len(current) > 0 {
					res = append(res, trimSuffix(current, '\n'))
				}
				wrapped := hardWrap(line, chunkLen)
				for _, chunk := range wrapped[:len(wrapped)-1] {
					res = append(res, chunk)
				}
				current = append(wrapped[len(wrapped)-1], '\n')
			}
		case len(current)+len(line) >= chunkLen:
			{
				res = append(res, trimSuffix(current, '\n')) // trim last \n from message
				current = append(line, '\n')
			}
		default:
			{
				current = append(current, append(line, '\n')...)
			}
		}
	}
	res = append(res, trimSuffix(current, '\n'))
	return res
}

// WrapString wrap adaptation for strings instead of runes
func WrapString(s string, chunkLen int) []string {
	return convertRuneSliceSlice(wrap([]rune(s), chunkLen))
}
