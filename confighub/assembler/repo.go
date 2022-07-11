package assembler

import (
	"bufio"
	"errors"
	"fmt"
	"gopkg.in/yaml.v3"
	"os"
	"path/filepath"
	"strings"
)

const (
	IncludeStatement = "#!include "
)

type RepoLayout struct {
	Params         string
	Templates      string
	Merge          string
	Blocks         string
	BackendOutput  string
	FrontendOutput string
}

var DefaultRepoLayout = &RepoLayout{
	Params:         "./parameters",
	Templates:      "./templates",
	Blocks:         "./templates/blocks",
	Merge:          "./merge",
	BackendOutput:  "./backend-output",
	FrontendOutput: "./frontend-output",
}

type RepoController struct {
	path   string
	layout *RepoLayout
}

type ConfigParameters map[string]interface{}

func NewRepoController(repoPath string) *RepoController {
	return &RepoController{
		path:   repoPath,
		layout: DefaultRepoLayout,
	}
}

// GetParameters method merges all parameter files into one map with later files taking priority
func (r *RepoController) GetParameters(path string, raw map[string]interface{}) (ConfigParameters, error) {
	result := make(map[string]interface{})

	base, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	paths, err := getIncludedPaths(filepath.Join(base, r.path, r.layout.Params), path)
	if err != nil {
		return nil, err
	}
	for _, resolvedPath := range paths {
		params, err := readYaml(resolvedPath)
		if err != nil {
			return nil, err
		}
		updateMap(&result, params)
	}

	// as a last step update the map with raw params as they are specified
	// on service level and should always take the highest priority
	updateMap(&result, raw)

	return result, nil
}

func (r *RepoController) GetTemplate(path string) ([]byte, error) {
	base, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(base, r.path, r.layout.Templates, path))
}

func (r *RepoController) SaveConfigBackend(dir, suffix, ext string, params ConfigParameters, data []byte) error {
	s, ok := params["infra_system"]
	if !ok {
		return errors.New("infra_system key is missed in parameters")
	}
	system, ok := s.(string)
	if !ok {
		return errors.New("conversion to string failed for infra_system key")
	}
	c, ok := params["infra_cluster"]
	if !ok {
		return errors.New("infra_cluster key is missed in parameters")
	}
	cluster, ok := c.(string)
	if !ok {
		return errors.New("conversion to string failed for infra_cluster key")
	}
	b, ok := params["business_suffix"]
	if !ok {
		return errors.New("business_suffix key is missed in parameters")
	}
	businessSuffix, ok := b.(string)
	if !ok {
		return errors.New("conversion to string failed for business_suffix key")
	}
	base, err := os.Getwd()
	if err != nil {
		return err
	}
	fullName := filepath.Join(base, r.path, r.layout.BackendOutput, dir, system, cluster+businessSuffix+suffix+ext)
	err = os.MkdirAll(filepath.Dir(fullName), 0770)
	if err != nil {
		return err
	}
	err = os.WriteFile(fullName, data, 0600)
	if err != nil {
		return err
	}
	return nil
}

func (r *RepoController) SaveConfigFrontend(dir, ext string, params ConfigParameters, data []byte) error {
	c, ok := params["cluster"]
	if !ok {
		return errors.New("cluster key is missed in parameters")
	}
	cluster, ok := c.(string)
	if !ok {
		return errors.New("conversion to string failed for cluster key")
	}
	e, ok := params["env"]
	if !ok {
		return errors.New("env key is missed in parameters")
	}
	env, ok := e.(string)
	if !ok {
		return errors.New("conversion to string failed for env key")
	}
	p, ok := params["provider"]
	if !ok {
		return errors.New("provider key is missed in parameters")
	}
	provider, ok := p.(string)
	if !ok {
		return errors.New("conversion to string failed for provider key")
	}
	base, err := os.Getwd()
	if err != nil {
		return err
	}
	fullName := filepath.Join(base, r.path, r.layout.FrontendOutput, dir, fmt.Sprintf("%s-%s-%s%s", cluster, env, provider, ext))
	err = os.MkdirAll(filepath.Dir(fullName), 0770)
	if err != nil {
		return err
	}
	err = os.WriteFile(fullName, data, 0600)
	if err != nil {
		return err
	}
	return nil
}

func readYaml(path string) (map[string]interface{}, error) {
	ext := filepath.Ext(path)
	if ext != ".yaml" && ext != ".yml" {
		return nil, errors.New("Unsupported type of parameters file: " + path)
	}
	m := make(map[string]interface{})
	out, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	err = yaml.Unmarshal(out, &m)
	if err != nil {
		return nil, err
	}
	return m, nil
}

func getIncludedPaths(base, path string) ([]string, error) {
	// there will be at least 1 line in paths and that's the original file path
	paths := make([]string, 0, 1)

	ext := filepath.Ext(path)
	if ext != ".yaml" && ext != ".yml" {
		return nil, errors.New("Unsupported type of parameters file: " + path)
	}
	f, err := os.Open(filepath.Join(base, path))
	if err != nil {
		return nil, err
	}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, IncludeStatement) {
			includedPath := strings.TrimPrefix(line, IncludeStatement)
			paths = append(paths, filepath.Join(base, includedPath))
		} else if line != "" {
			// make sure includes can only be used in the beginning
			break
		}
	}
	return append(paths, filepath.Join(base, path)), nil
}

// updateMap function recursively updates map a with values from map b
// a is pointer to a map because it's updated in-place, while b is an actual map
func updateMap(a *map[string]interface{}, b map[string]interface{}) {
	for k, v := range b {
		// if that key exists in the original map, check if it's a map we can merge
		if av, ok := (*a)[k]; ok {
			aInner, aok := av.(map[string]interface{})
			bInner, bok := v.(map[string]interface{})
			if aok && bok {
				// if a[k] exists and both a[k] and b[k] are maps, merge them
				updateMap(&aInner, bInner)
				// this continue skips the statement after conditions
				continue
			}
		}

		// if a[k] exists and is a map but b[k] is not a map, or
		// if a[k] exists and is not a map, or
		// if a[k] does not exist, then
		// b[k] takes priority
		(*a)[k] = v
	}
}
