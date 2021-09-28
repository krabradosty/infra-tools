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

func hardWrap(s string, chunkLen int) []string {
	segments := int(math.Ceil(float64(len(s)) / float64(chunkLen)))
	res := make([]string, 0, segments)
	for x := 0; x < segments; x++ {
		res = append(res, s[x*chunkLen:min((x+1)*chunkLen, len(s))])
	}
	return res
}

func Wrap(s string, chunkLen int) []string {
	res := make([]string, 0)
	var current string
	lines := strings.Split(s, "\n")
	for _, line := range lines {
		switch {
		case len(line) >= chunkLen:
			{
				if len(current) > 0 {
					res = append(res, current)
				}
				wrapped := hardWrap(line, chunkLen-1)
				for _, chunk := range wrapped[:len(wrapped)-1] {
					res = append(res, chunk)
				}
				current = wrapped[len(wrapped)-1] + "\n"
			}
		case len(current)+len(line) >= chunkLen:
			{
				res = append(res, current)
				current = line + "\n"
			}
		default:
			{
				current += line + "\n"
			}
		}
	}
	res = append(res, current)
	return res
}
