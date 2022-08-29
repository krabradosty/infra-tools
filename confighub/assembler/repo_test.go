package assembler

import (
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestUpdateMap(t *testing.T) {
	m1 := map[string]interface{}{
		"first":  "first_original_value",
		"second": "second_original_value",
		"third": map[string]interface{}{
			"third_nested": "third_nested_original_value",
		},
		"fourth": map[string]interface{}{
			"fourth_nested": "fourth_nested_original_value",
			"fourth_nested_slice": []interface{}{
				"fourth_nested_slice_0_original_value",
				"fourth_nested_slice_1_original_value",
			},
			"fourth_nested_map": map[string]interface{}{
				"fourth_nested_map_nested": "fourth_nested_map_nested_original_value",
			},
		},
	}
	m2 := map[string]interface{}{
		"second": "second_updated_value",
		"fourth": map[string]interface{}{
			"fourth_nested_slice": "fourth_nested_slice_updated_value",
			"fourth_nested_map": map[string]interface{}{
				"fourth_nested_map_second_nested": "fourth_nested_map_second_nested_updated_value",
			},
		},
		"fourth_nested": "root_fourth_nested_updated_value",
		"fifth":         "fifth_updated_value",
		"sixth": map[string]interface{}{
			"sixth_nested": "sixth_nested_updated_value",
		},
	}

	// what we expect to happen, is for m2 to replace all the values that collide and add new ones
	expect := map[string]interface{}{
		"first":  "first_original_value",
		"second": "second_updated_value",
		"third": map[string]interface{}{
			"third_nested": "third_nested_original_value",
		},
		"fourth": map[string]interface{}{
			"fourth_nested":       "fourth_nested_original_value",
			"fourth_nested_slice": "fourth_nested_slice_updated_value",
			"fourth_nested_map": map[string]interface{}{
				"fourth_nested_map_nested":        "fourth_nested_map_nested_original_value",
				"fourth_nested_map_second_nested": "fourth_nested_map_second_nested_updated_value",
			},
		},
		"fourth_nested": "root_fourth_nested_updated_value",
		"fifth":         "fifth_updated_value",
		"sixth": map[string]interface{}{
			"sixth_nested": "sixth_nested_updated_value",
		},
	}

	updateMap(m1, m2)
	assert.Equal(t, expect, m1)
}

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
			res, err := getStringValueByPath(c.i, c.path)
			if c.expectedError {
				require.NotNil(t, err)
			} else {
				require.Nil(t, err)
				assert.Equal(t, c.expectedValue, res)
			}
		})
	}
}

func TestInterpolateInterfaceParameter(t *testing.T) {
	cases := []struct {
		name          string
		i             interface{}
		expected      interface{}
		expectedError bool
	}{
		{
			name: "SequentialMap",
			i: map[string]interface{}{
				"key1": "value1",
				"key2": "{{.key1}}",
				"key3": map[string]interface{}{
					"key1": "value2",
				},
				"key4": "{{.key3.key1}}",
			},
			expected: map[string]interface{}{
				"key1": "value1",
				"key2": "value1",
				"key3": map[string]interface{}{
					"key1": "value2",
				},
				"key4": "value2",
			},
			expectedError: false,
		},
		{
			name: "NonSequentialMap",
			i: map[string]interface{}{
				"key1": "{{.key2}}",
				"key2": "value1",
				"key3": "{{.key4.key1}}",
				"key4": map[string]interface{}{
					"key1": "value2",
				},
			},
			expected: map[string]interface{}{
				"key1": "value1",
				"key2": "value1",
				"key3": "value2",
				"key4": map[string]interface{}{
					"key1": "value2",
				},
			},
			expectedError: false,
		},
		{
			name: "NonSequentialMapWithSlices",
			i: map[string]interface{}{
				"key1": "{{.key2.1.key1}}",
				"key2": []interface{}{
					"value1",
					map[string]interface{}{
						"key1": "{{.key3.0}}",
					},
				},
				"key3": []interface{}{
					"{{.key2.0}}",
				},
			},
			expected: map[string]interface{}{
				"key1": "value1",
				"key2": []interface{}{
					"value1",
					map[string]interface{}{
						"key1": "value1",
					},
				},
				"key3": []interface{}{
					"value1",
				},
			},
			expectedError: false,
		},
		{
			name: "NonSequentialMapWithSlicesAndFunctions",
			i: map[string]interface{}{
				"key1": "{{jsonify .key2.1.key1}}",
				"key2": []interface{}{
					"value1",
					map[string]interface{}{
						"key1": "{{ToLower .key3.0}}",
					},
				},
				"key3": []interface{}{
					"{{ToUpper .key2.0}}",
				},
			},
			expected: map[string]interface{}{
				"key1": "\"value1\"",
				"key2": []interface{}{
					"value1",
					map[string]interface{}{
						"key1": "value1",
					},
				},
				"key3": []interface{}{
					"VALUE1",
				},
			},
			expectedError: false,
		},
		{
			name: "NonSequentialMapWithSlicesAndFunctionsAndTemplating",
			i: map[string]interface{}{
				"key1": "{{if eq .key2.1.key1 \"VALUE1\"}}{{jsonify .key2.1.key1}}{{else}}unknown{{end}}",
				"key2": []interface{}{
					"value1",
					map[string]interface{}{
						"key1": "{{.key3.0}}",
					},
				},
				"key3": []interface{}{
					"{{ToUpper .key2.0}}",
				},
			},
			expected: map[string]interface{}{
				"key1": "\"VALUE1\"",
				"key2": []interface{}{
					"value1",
					map[string]interface{}{
						"key1": "VALUE1",
					},
				},
				"key3": []interface{}{
					"VALUE1",
				},
			},
			expectedError: false,
		},
	}

	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			initial := c.i
			err := interpolateInterfaceParameter(initial, initial, nil)
			if c.expectedError {
				require.NotNil(t, err)
			} else {
				require.Nil(t, err)
				assert.Equal(t, c.expected, initial)
			}
		})
	}
}
