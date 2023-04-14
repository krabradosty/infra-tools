// Package dspath provides support for dot-separated paths
package dspath

import (
	"fmt"
	"strconv"
	"strings"
)

func GetAnyValueByDsp(i any, dsp string) (any, error) {
	if dsp == "." {
		return i, nil
	}
	path := strings.Split(dsp, ".")
	return GetAnyValueByPath(i, path)
}

func GetStringValueByDsp(i any, dsp string) (string, error) {
	v, err := GetAnyValueByDsp(i, dsp)
	if err != nil {
		return "", err
	}
	if vs, ok := v.(string); ok {
		return vs, nil
	}
	return "", fmt.Errorf("get:failed to find string value at given path \"%s\"", dsp)
}

// GetAnyValueByPath gets any value from map[string]any or []any
// by its path represented as []string
// every element of path must be either string key (for map[string]any),
// or string representation of integer index (for []any)
func GetAnyValueByPath(i any, path []string) (any, error) {
	if len(path) == 0 {
		return i, nil
	}
	var v any
	var err error
	if m, ok := i.(map[string]any); ok {
		v, err = getMapAnyValue(m, path[0])
	} else if s, ok := i.([]any); ok {
		v, err = getSliceAnyValue(s, path[0])
	}
	if err != nil {
		return nil, err
	}
	return GetAnyValueByPath(v, path[1:])
}

// GetStringValueByPath gets string value from map[string]any or []any
// by its path represented as []string
// every element of path must be either string key (for map[string]any),
// or string representation of integer index (for []any)
func GetStringValueByPath(i any, path []string) (string, error) {
	v, err := GetAnyValueByPath(i, path)
	if err != nil {
		return "", err
	}
	if vs, ok := v.(string); ok {
		return vs, nil
	}
	return "", fmt.Errorf("get:failed to find string value at given path \"%s\"", path)
}

// getMapAnyValue gets a value from map[string]any by string key
// returns an error if key does not exist in map
func getMapAnyValue(m map[string]any, key string) (any, error) {
	if v, ok := m[key]; ok {
		return v, nil
	}
	return nil, fmt.Errorf("get:failed to find value in map at given key \"%s\"", key)
}

// getSliceAnyValue gets a value from []any by string representation of integer index
// returns an error if index is outside of slice boundaries
func getSliceAnyValue(s []any, index string) (any, error) {
	iindex, err := strconv.Atoi(index)
	if err != nil {
		return nil, err
	}
	if (iindex > len(s)-1) || (iindex < 0) {
		return nil, fmt.Errorf("get:failed to find value in slice at given index \"%s\"", index)
	}
	return s[iindex], nil
}

// ReplaceStringValueByPath replaces a string value in map[string]any or []any
// at path represented as []string with another string value
// every element of path must be either string key (for map[string]any),
// or string representation of integer index (for []any)
func ReplaceStringValueByPath(i any, path []string, value string) error {
	if len(path) == 1 {
		return replaceAnyStringValue(i, path[0], value)
	}
	if m, ok := i.(map[string]any); ok {
		return ReplaceStringValueByPath(m[path[0]], path[1:], value)
	} else if s, ok := i.([]any); ok {
		index, err := strconv.Atoi(path[0])
		if err != nil {
			return fmt.Errorf("replace:failed to convert given index to int \"%s\"", path[0])
		}
		return ReplaceStringValueByPath(s[index], path[1:], value)
	}
	return fmt.Errorf("replace:failed to find string value at given path \"%s\"", path)
}

// replaceAnyStringValue replaces a string value in map[string]any or []any
// at key with another string value
// key must be either string key (for map[string]any),
// or string representation of integer index (for []any)
func replaceAnyStringValue(i any, key, value string) error {
	if m, ok := i.(map[string]any); ok {
		return replaceMapStringValue(m, key, value)
	} else if s, ok := i.([]any); ok {
		return replaceSliceStringValue(s, key, value)
	}
	return fmt.Errorf("replace:unknown any type")
}

// replaceMapStringValue replaces a string value in map[string]any at key with another string value
// returns an error if key is either missing or is not a string value
func replaceMapStringValue(m map[string]any, key, value string) error {
	if v, ok := m[key]; ok {
		if _, ok := v.(string); ok {
			m[key] = value
			return nil
		}
	}
	return fmt.Errorf("replace:failed to find string value in map at given key \"%s\"", key)
}

// replaceSliceStringValue replaces a string value in []any at key, which is a string representation
// of integer index, with another string value
// returns an error if index is outside of slice boundaries or if value at index is not a string
func replaceSliceStringValue(s []any, index, value string) error {
	iindex, err := strconv.Atoi(index)
	if err != nil {
		return err
	}
	if (iindex > len(s)-1) || (iindex < 0) {
		return fmt.Errorf("replace:failed to find value in slice at given index \"%s\"", index)
	}
	if _, ok := s[iindex].(string); ok {
		s[iindex] = value
		return nil
	}
	return fmt.Errorf("replace:failed to find string value in slice at given index \"%s\"", index)
}
