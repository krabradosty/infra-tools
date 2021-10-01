// Package textwrap provides function to wrap strings at certain length returning slice of strings with length not exceeding desired
package textwrap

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

func runeSlicesEqual(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i, v := range a {
		if v != b[i] {
			return false
		}
	}
	return true
}

// hardWrap simple function segmenting []rune into [][]rune where each []rune is of size chunkLen or less
func hardWrap(runes []rune, chunkLen int) [][]rune {
	if runeSlicesEqual(runes, []rune("")) || chunkLen <= 0 {
		return [][]rune{runes}
	}
	segments := int(math.Ceil(float64(len(runes)) / float64(chunkLen)))
	res := make([][]rune, 0, segments)
	for x := 0; x < segments; x++ {
		res = append(res, runes[x*chunkLen:min((x+1)*chunkLen, len(runes))])
	}
	return res
}

// wrap function trying to wrap []rune into chunks (with max size of chunkLen) by splitting them by newlines where possible (otherwise resorting to hardWrap)
func wrap(runes []rune, chunkLen int) [][]rune {
	if runeSlicesEqual(runes, []rune("")) || chunkLen <= 0 {
		return [][]rune{runes}
	}
	res := make([][]rune, 0)
	var current []rune
	lines := convertStringSlice(strings.Split(string(runes), "\n"))
	for _, line := range lines {
		switch {
		case len(line) >= chunkLen:
			{
				if trimmed := trimSuffix(current, '\n'); len(trimmed) > 0 { // Avoid empty messages in-between
					res = append(res, trimmed)
				}
				wrapped := hardWrap(line, chunkLen)
				res = append(res, wrapped[:len(wrapped)-1]...)
				current = append(wrapped[len(wrapped)-1], '\n')
			}
		case len(current)+len(line) > chunkLen: // Because last added \n is trimmed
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
	if trimmed := trimSuffix(current, '\n'); len(trimmed) > 0 { // Avoid empty messages at the end
		res = append(res, trimmed)
	}
	return res
}

// WrapString wrap adaptation for strings instead of runes
func WrapString(s string, chunkLen int) []string {
	return convertRuneSliceSlice(wrap([]rune(s), chunkLen))
}
