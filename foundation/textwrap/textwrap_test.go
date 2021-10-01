package textwrap

import "testing"

func TestMin(t *testing.T) {
	cases := []struct {
		name     string
		arg1     int
		arg2     int
		expected int
	}{
		{
			name:     "FirstSmallerThanSecond",
			arg1:     2,
			arg2:     10,
			expected: 2,
		},
		{
			name:     "SecondSmallerThanFirst",
			arg1:     155,
			arg2:     5,
			expected: 5,
		},
		{
			name:     "NegativeFirstSmallerThanSecond",
			arg1:     -10,
			arg2:     10,
			expected: -10,
		},
		{
			name:     "NegativeSecondSmallerThanFirst",
			arg1:     -55,
			arg2:     -105,
			expected: -105,
		},
		{
			name:     "Equal",
			arg1:     984,
			arg2:     984,
			expected: 984,
		},
	}

	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			if res := min(c.arg1, c.arg2); res != c.expected {
				t.Errorf("Expected %v = min(%v, %v), got %v\n", c.expected, c.arg1, c.arg2, res)
			}
		})
	}
}

func TestHardWrap(t *testing.T) {
	cases := []struct {
		name        string
		inputRunes  []rune
		chunkLength int
		expected    [][]rune
	}{
		{
			name:        "NoWrap",
			inputRunes:  []rune("test string"),
			chunkLength: 100,
			expected: [][]rune{
				[]rune("test string"),
			},
		},
		{
			name:        "SingleWrap",
			inputRunes:  []rune("test string"),
			chunkLength: 6,
			expected: [][]rune{
				[]rune("test s"),
				[]rune("tring"),
			},
		},
		{
			name:        "MultipleWraps",
			inputRunes:  []rune("test string\n\ttesting case\t\tsomething"),
			chunkLength: 10,
			expected: [][]rune{
				[]rune("test strin"),
				[]rune("g\n\ttesting"),
				[]rune(" case\t\tsom"),
				[]rune("ething"),
			},
		},
		{
			name:        "NonASCII",
			inputRunes:  []rune("тестовый ввод длиной в 33 символа"),
			chunkLength: 7,
			expected: [][]rune{
				[]rune("тестовы"),
				[]rune("й ввод "),
				[]rune("длиной "),
				[]rune("в 33 си"),
				[]rune("мвола"),
			},
		},
		{
			name:        "EmptyString",
			inputRunes:  []rune(""),
			chunkLength: 42,
			expected: [][]rune{
				[]rune(""),
			},
		},
		{
			name:        "ZeroChunks",
			inputRunes:  []rune("test"),
			chunkLength: 0,
			expected: [][]rune{
				[]rune("test"),
			},
		},
		{
			name:        "NegativeChunks",
			inputRunes:  []rune("test"),
			chunkLength: -15,
			expected: [][]rune{
				[]rune("test"),
			},
		},
	}

	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			if res := hardWrap(c.inputRunes, c.chunkLength); !runeSlicesOfSlicesEqual(res, c.expected) {
				t.Errorf("Input runes: %q\nChunk length: %d\nExpected %v, got %v", c.inputRunes, c.chunkLength, c.expected, res)
			}
		})
	}
}

func TestWrapString(t *testing.T) {
	cases := []struct {
		name        string
		inputString string
		chunkLength int
		expected    []string
	}{
		{
			name:        "NoWrap",
			inputString: "test string",
			chunkLength: 100,
			expected: []string{
				"test string",
			},
		},
		{
			name:        "SingleWrap",
			inputString: "test line 1\ntest line 2",
			chunkLength: 12,
			expected: []string{
				"test line 1",
				"test line 2",
			},
		},
		{
			name:        "MultipleWraps",
			inputString: "test string\n\ttesting case\t\tsomething",
			chunkLength: 10,
			expected: []string{
				"test strin",
				"g",
				"\ttesting c",
				"ase\t\tsomet",
				"hing",
			},
		},
		{
			name:        "MixedMultipleWraps",
			inputString: "short line\nloooooooooooong line\nanother short",
			chunkLength: 13,
			expected: []string{
				"short line",
				"loooooooooooo",
				"ng line",
				"another short",
			},
		},
		{
			name:        "LongerChunks",
			inputString: "short line\nanother short\nloooooooooooooooooooooooooooooooooooooooooong line\nyet\nanother short",
			chunkLength: 26,
			expected: []string{
				"short line\nanother short",
				"looooooooooooooooooooooooo",
				"ooooooooooooooooong line",
				"yet\nanother short",
			},
		},
		{
			name:        "NonASCII",
			inputString: "тестовый\nввод\nдлиной\nв\n33\nсимвола\nиещеоднослово",
			chunkLength: 8,
			expected: []string{
				"тестовый",
				"ввод",
				"длиной\nв",
				"33",
				"символа",
				"иещеодно",
				"слово",
			},
		},
		{
			name:        "EmptyString",
			inputString: "",
			chunkLength: 10,
			expected: []string{
				"",
			},
		},
		{
			name:        "ZeroChunks",
			inputString: "test\nsplit",
			chunkLength: 0,
			expected: []string{
				"test\nsplit",
			},
		},
		{
			name:        "NegativeChunks",
			inputString: "test\nsplit",
			chunkLength: -15,
			expected: []string{
				"test\nsplit",
			},
		},
	}

	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			if res := WrapString(c.inputString, c.chunkLength); !stringSlicesEqual(res, c.expected) {
				t.Errorf("Input string: %q\nChunk length: %d\nExpected %v, got %v", c.inputString, c.chunkLength, c.expected, res)
			}
		})
	}
}

func runeSlicesOfSlicesEqual(a, b [][]rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i, v := range a {
		if !runeSlicesEqual(v, b[i]) {
			return false
		}
	}
	return true
}

func stringSlicesEqual(a, b []string) bool {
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
