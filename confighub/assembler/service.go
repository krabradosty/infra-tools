package assembler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	paramsPath   string
	rawParams    map[string]interface{}
	templatePath string
	outputDir    string
	outputSuffix string
	outputType   string
	logger       *zap.SugaredLogger
	repo         *RepoController
}

var templateFunctions = template.FuncMap{
	"ToUpper":      strings.ToUpper,
	"ToLower":      strings.ToLower,
	"jsonify":      jsonify,
	"lastElement":  lastElement,
	"concatSlices": concatSlices,
}

func (s *ServiceAssembler) Start(_ context.Context, wg *sync.WaitGroup, fail chan FailedService) {
	s.logger.Info("Service assembly has been started")
	defer wg.Done()
	params, err := s.repo.GetParameters(s.paramsPath, s.rawParams)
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

	switch s.outputType {
	case "backend":
		err = s.repo.SaveConfigBackend(s.outputDir, s.outputSuffix, filepath.Ext(s.templatePath), params, doc.Bytes())
	case "frontend":
		err = s.repo.SaveConfigFrontend(s.outputDir, filepath.Ext(s.templatePath), params, doc.Bytes())
	default:
		err = errors.New("invalid output type")
	}
	if err != nil {
		s.logger.Error("Fail to save config file:", err)
		fail <- FailedService{cluster: s.cluster, name: s.service}
		return
	}
}

// jsonify basically returns json.Marshal of its argument
func jsonify(m reflect.Value) (string, error) {
	ba, err := json.MarshalIndent(m.Interface(), "", "  ")
	return string(ba), err
}

// lastElement returns true if index i corresponds to the last element of slice s
func lastElement(i int, s []interface{}) bool {
	return i == (len(s) - 1)
}

// concatSlices is somewhat of a replacement for append because built-ins can only be called and not used in maps
func concatSlices(a, b []interface{}) []interface{} {
	return append(a, b...)
}
