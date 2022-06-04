package assembler

import (
	"bytes"
	"context"
	"go.uber.org/zap"
	"strings"
	"sync"
	"text/template"
)

type ServiceAssembler struct {
	cluster      string
	service      string
	paramsPath   string
	templatePath string
	logger       *zap.SugaredLogger
	repo         *RepoController
}

var templateFunctions = template.FuncMap{
	"ToUpper": strings.ToUpper,
}

func (s *ServiceAssembler) Start(ctx context.Context, wg *sync.WaitGroup, fail chan FailedService) {
	s.logger.Info("Service assembly has been started")
	defer wg.Done()
	params, err := s.repo.GetParameters(s.paramsPath)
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

	err = s.repo.SaveConfigLegacy(s.service, params, doc.Bytes())
	if err != nil {
		s.logger.Error("Fail to save config file:", err)
		fail <- FailedService{cluster: s.cluster, name: s.service}
		return
	}
}
