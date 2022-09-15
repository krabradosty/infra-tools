package assembler

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"gopkg.in/yaml.v3"
	"infra-tools/foundation/dspath"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"text/template"
)

const (
	ImportStatement = "#!import "
	ParameterRegexp = `\{\{(?:(?:[^}.]+? )?\.([^} ]+)[^}.]*?)\}\}`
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
		updateMap(result, params)
	}

	// as a last step update the map with raw params as they are specified
	// on service level and should always take the highest priority
	updateMap(result, raw)

	err = interpolateInterfaceParameter(result, result, nil)
	if err != nil {
		return nil, err
	}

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
		p = ""
	}
	provider, ok := p.(string)
	if !ok {
		return errors.New("conversion to string failed for provider key")
	}
	base, err := os.Getwd()
	if err != nil {
		return err
	}
	var fullName string
	if provider == "" {
		fullName = filepath.Join(base, r.path, r.layout.FrontendOutput, dir, fmt.Sprintf("%s-%s%s", cluster, env, ext))
	} else {
		fullName = filepath.Join(base, r.path, r.layout.FrontendOutput, dir, fmt.Sprintf("%s-%s-%s%s", cluster, env, provider, ext))
	}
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

// readYaml reads yaml file from path and unmarshals it into a map[string]interface{}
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

// getIncludedPaths gets all paths imported into a parameters file
// it returns []string containing original file path and all the imported ones in order
// import statements can only be placed in the beginning of the file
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
		if strings.HasPrefix(line, ImportStatement) {
			includedPath := strings.TrimPrefix(line, ImportStatement)
			paths = append(paths, filepath.Join(base, includedPath))
		} else if line != "" {
			// make sure includes can only be used in the beginning
			break
		}
	}
	err = f.Close()
	if err != nil {
		return nil, err
	}
	return append(paths, filepath.Join(base, path)), nil
}

// updateMap recursively updates map a with values from map b
func updateMap(a, b map[string]interface{}) {
	for k, v := range b {
		// if that key exists in the original map, check if it's a map we can merge
		if av, ok := a[k]; ok {
			aInner, aok := av.(map[string]interface{})
			bInner, bok := v.(map[string]interface{})
			if aok && bok {
				// if a[k] exists and both a[k] and b[k] are maps, merge them
				updateMap(aInner, bInner)
				// this "continue" skips the statement after conditions
				continue
			}
		}

		// if a[k] exists and is a map but b[k] is not a map, or
		// if a[k] exists and is not a map, or
		// if a[k] does not exist, then
		// b[k] takes priority
		a[k] = v
	}
}

// interpolateInterfaceParameter recursively interpolates all parameterized strings
// in map[string]interface{} or []interface{}, or interpolates a string with interpolateStringParameter
// technically by design of assembler specifically io will always be map[string]interface{},
// but the function is generic and should work regardless
func interpolateInterfaceParameter(io, i interface{}, p []string) error {
	if vmap, ok := i.(map[string]interface{}); ok {
		for k, v := range vmap {
			if err := interpolateInterfaceParameter(io, v, append(p, k)); err != nil {
				return err
			}
		}
	} else if vslice, ok := i.([]interface{}); ok {
		for idx, v := range vslice {
			if err := interpolateInterfaceParameter(io, v, append(p, strconv.Itoa(idx))); err != nil {
				return err
			}
		}
	} else if _, ok := i.(string); ok {
		if err := interpolateStringParameter(io, p, nil); err != nil {
			return err
		}
	}
	return nil
}

// interpolateStringParameter recursively interpolates parameterized input string and all the strings it depends on
// it does technically support functions from templateFunctions and other text/template features, but
// they are somewhat limited/changed
//  1. all the keys referenced have to have string values
//     for example, you can't use jsonify on a map/slice in parameters, only in templates themselves
//     (but you can use jsonify on strings, not that it's very useful)
//     in the same way, you can't use index function (index .key1 1 will always throw an error)
//  2. instead of index, you can directly reference slice indices in parameter path
//     e.g. .key1.1
//  3. methods cannot be used at all (if they are ever added to the templateFunctions anyway)
//  4. anything that breaks the (very basic) ParameterRegexp will throw an error
func interpolateStringParameter(i interface{}, p, takenPath []string) error {
	dsp := strings.Join(p, ".")
	if containsString(takenPath, dsp) {
		return errors.New("circular references detected during parameter interpolation")
	}
	re := regexp.MustCompile(ParameterRegexp)
	pv, err := dspath.GetStringValueByPath(i, p)
	if err != nil {
		return err
	}
	matches := re.FindAllStringSubmatch(pv, -1)
	if len(matches) == 0 {
		return nil
	}
	for _, match := range matches {
		matchPath := strings.Split(match[1], ".")
		err := interpolateStringParameter(i, matchPath, append(takenPath, dsp))
		if err != nil {
			return err
		}
		nv, err := dspath.GetStringValueByPath(i, matchPath)
		if err != nil {
			return err
		}
		// replace parameter (e.g. {{.key1.key2}}) with string value (e.g. {{"value"}}), for
		// either directly substituting it (e.g. {{"value"}} == value
		// or using it in a function from FuncMap (e.g. {{ToUpper "value"}} == value
		//
		// useful because getting values with getStringValueByPath is more convenient than with text/template
		// in case slice values are used
		// for example, it's more convenient to write .key1.0.key2.1.key3
		// than it is to write (index (index .key1 0).key2 1).key3
		// not sure how useful it really is, but it's there for consistent experience
		matchReplaced := strings.Replace(match[0], "."+match[1], fmt.Sprintf("\"%s\"", nv), -1)
		pv = strings.Replace(pv, match[0], matchReplaced, -1)
	}
	err = dspath.ReplaceStringValueByPath(i, p, pv)
	if err != nil {
		return err
	}
	t, err := template.New(fmt.Sprintf("parameter_%s", dsp)).Funcs(templateFunctions).Option("missingkey=error").Parse(pv)
	if err != nil {
		return err
	}
	var rendered bytes.Buffer
	err = t.Execute(&rendered, i)
	if err != nil {
		return err
	}
	pv = rendered.String()
	return dspath.ReplaceStringValueByPath(i, p, pv)
}

// containsString function tests if slice of strings contains an element
func containsString(s []string, e string) bool {
	for _, i := range s {
		if e == i {
			return true
		}
	}
	return false
}
