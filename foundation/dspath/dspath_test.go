package dspath

import (
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestGetStringValueByPath(t *testing.T) {
	testMap := map[string]interface{}{
		"key1": ".key1_value",
		"key2": map[string]interface{}{
			"key1": map[string]interface{}{
				"key1": ".key2.key1.key1_value",
			},
			"key2": []interface{}{
				"value1",
				map[string]interface{}{
					"key1": ".key2.key2.1.key1_value",
				},
			},
		},
	}

	testSlice := []interface{}{
		".0_value",
		[]interface{}{
			".1.0_value",
			map[string]interface{}{
				"key1": ".1.1.key1_value",
				"key2": []interface{}{
					".1.1.key2.0_value",
				},
			},
		},
	}

	cases := []struct {
		name          string
		i             interface{}
		path          []string
		expectedValue string
		expectedError bool
	}{
		{
			name:          "PlainMapValue",
			i:             testMap,
			path:          []string{"key1"},
			expectedValue: ".key1_value",
			expectedError: false,
		},
		{
			name:          "PlainSliceValue",
			i:             testSlice,
			path:          []string{"0"},
			expectedValue: ".0_value",
			expectedError: false,
		},
		{
			name:          "OnlyNestedMaps",
			i:             testMap,
			path:          []string{"key2", "key1", "key1"},
			expectedValue: ".key2.key1.key1_value",
			expectedError: false,
		},
		{
			name:          "OnlyNestedSlices",
			i:             testSlice,
			path:          []string{"1", "0"},
			expectedValue: ".1.0_value",
			expectedError: false,
		},
		{
			name:          "MixedNestedStartingWithMap",
			i:             testMap,
			path:          []string{"key2", "key2", "1", "key1"},
			expectedValue: ".key2.key2.1.key1_value",
			expectedError: false,
		},
		{
			name:          "MixedNestedStartingWithSlice",
			i:             testSlice,
			path:          []string{"1", "1", "key2", "0"},
			expectedValue: ".1.1.key2.0_value",
			expectedError: false,
		},
		{
			name:          "NonexistentValueInMap",
			i:             testMap,
			path:          []string{"key2", "key2", "1", "nonexistent"},
			expectedValue: "",
			expectedError: true,
		},
		{
			name:          "NonexistentValueInSlice",
			i:             testSlice,
			path:          []string{"1", "1", "key2", "1"},
			expectedValue: "",
			expectedError: true,
		},
		{
			name:          "NonStringValue",
			i:             testMap,
			path:          []string{"key2", "key2", "1"},
			expectedValue: "",
			expectedError: true,
		},
	}

	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			res, err := GetStringValueByPath(c.i, c.path)
			if c.expectedError {
				require.NotNil(t, err)
			} else {
				require.Nil(t, err)
				assert.Equal(t, c.expectedValue, res)
			}
		})
	}
}
