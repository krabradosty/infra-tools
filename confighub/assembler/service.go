package assembler

import (
	"bytes"
	"context"
	"go.uber.org/zap"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"text/template"
)

type ServiceAssembler struct {
	cluster      string
	service      string
	paramsPaths  []string
	rawParams    map[string]interface{}
	templatePath string
	outputDir    string
	outputSuffix string
	saveFrontend bool
	logger       *zap.SugaredLogger
	repo         *RepoController
}

var templateFunctions = template.FuncMap{
	"ToUpper": strings.ToUpper,
	"get":     get,
}

func (s *ServiceAssembler) Start(_ context.Context, wg *sync.WaitGroup, fail chan FailedService) {
	s.logger.Info("Service assembly has been started")
	defer wg.Done()
	params, err := s.repo.GetParameters(s.paramsPaths, s.rawParams)
	if err != nil {
		s.logger.Error("Fail to get parameters:", err)
		fail <- FailedService{cluster: s.cluster, name: s.service}
		return
	}
	b, err := s.repo.GetTemplate(s.templatePath)
	if err != nil {
		s.logger.Error("Fail to get template:", err)
		fail <- FailedService{cluster: s.cluster, name: s.service}
		return
	}
	t, err := template.New("config").Funcs(templateFunctions).Option("missingkey=error").Parse(string(b))
	if err != nil {
		s.logger.Error("Fail to parse template:", err)
		fail <- FailedService{cluster: s.cluster, name: s.service}
		return
	}
	var doc bytes.Buffer
	err = t.Execute(&doc, params)
	if err != nil {
		s.logger.Error("Fail to execute template:", err)
		fail <- FailedService{cluster: s.cluster, name: s.service}
		return
	}

	if s.saveFrontend {
		err = s.repo.SaveConfigFrontend(s.outputDir, filepath.Ext(s.templatePath), params, doc.Bytes())
		if err != nil {
			s.logger.Error("Fail to save frontend config file:", err)
			fail <- FailedService{cluster: s.cluster, name: s.service}
			return
		}
	} else {
		err = s.repo.SaveConfigLegacy(s.outputDir, s.outputSuffix, filepath.Ext(s.templatePath), params, doc.Bytes())
		if err != nil {
			s.logger.Error("Fail to legacy save config file:", err)
			fail <- FailedService{cluster: s.cluster, name: s.service}
			return
		}
	}
}

// get is almost the same as built-in index but in case the key does not exist it returns empty value
func get(m reflect.Value, keys ...string) reflect.Value {
	if len(keys) == 0 {
		return m
	}
	if !m.IsValid() {
		return reflect.Value{}
	} else if m.Kind() == reflect.Interface {
		m = m.Elem()
	}
	if m.Kind() != reflect.Map {
		return reflect.Value{}
	}
	v := m.MapIndex(reflect.ValueOf(keys[0]))
	return get(v, keys[1:]...)
}
