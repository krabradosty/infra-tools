package assembler

import (
	"errors"
	"gopkg.in/yaml.v3"
	"os"
	"path/filepath"
)

type RepoLayout struct {
	Params       string
	Templates    string
	Merge        string
	Blocks       string
	LegacyOutput string
}

var DefaultRepoLayout = &RepoLayout{
	Params:       "./parameters",
	Templates:    "./templates",
	Blocks:       "./templates/blocks",
	Merge:        "./merge",
	LegacyOutput: "./legacy-output",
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

func (r *RepoController) GetParameters(path string) (ConfigParameters, error) {
	ext := filepath.Ext(path)
	if ext != ".yaml" && ext != ".yml" {
		return nil, errors.New("Unsupported type of parameters file: " + path)
	}
	base, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	return readYaml(filepath.Join(base, r.path, r.layout.Params, path))
}

func (r *RepoController) GetTemplate(path string) ([]byte, error) {
	base, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(base, r.path, r.layout.Templates, path))
}

func (r *RepoController) SaveConfigLegacy(service string, params ConfigParameters, data []byte) error {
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
	base, err := os.Getwd()
	if err != nil {
		return err
	}
	fullName := filepath.Join(base, r.path, r.layout.LegacyOutput, service, system, cluster+"-cluster.ini")
	err = os.MkdirAll(filepath.Dir(fullName), 0770)
	if err != nil {
		return err
	}
	err = os.WriteFile(fullName, data, 0666)
	if err != nil {
		return err
	}
	return nil
}

func readYaml(path string) (map[string]interface{}, error) {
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
