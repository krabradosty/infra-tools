package assembler

import (
	"context"
	"errors"
	"fmt"
	"go.uber.org/zap"
	"infra-tools/confighub/config"
	"os"
	"path/filepath"
	"sync"
)

type Assembler struct {
	services map[string]*ServiceAssembler
	repo     *RepoController
	logger   *zap.SugaredLogger
	failures []FailedService
}

type FailedService struct {
	name    string
	cluster string
}

func InitAssembler(repoPath, outputType string, tasks map[string]*config.ClusterConfig, l *zap.SugaredLogger) *Assembler {
	repo := NewRepoController(repoPath)
	servicesTasks := make(map[string]*ServiceAssembler)
	for cluster, clusterConf := range tasks {
		for service, serviceConf := range clusterConf.ServicesInfo {
			key := fmt.Sprintf("%s:%s", cluster, service)
			templateDir := service
			if serviceConf.TemplateDir != "" {
				templateDir = serviceConf.TemplateDir
			}
			templatePath := filepath.Join(templateDir, clusterConf.Template)
			if serviceConf.Template != "" {
				templatePath = filepath.Join(templateDir, serviceConf.Template)
			}
			outputDir := service
			if serviceConf.OutputDir != "" {
				outputDir = serviceConf.OutputDir
			}
			outputSuffix := "-cluster"
			if serviceConf.OutputSuffix != "" {
				outputSuffix = serviceConf.OutputSuffix
			}

			servicesTasks[key] = &ServiceAssembler{
				cluster:      cluster,
				service:      service,
				paramsPaths:  clusterConf.ParamsPaths,
				rawParams:    serviceConf.Params,
				templatePath: templatePath,
				outputSuffix: outputSuffix,
				outputDir:    outputDir,
				outputType:   outputType,
				logger:       l.With("cluster", cluster, "service", service),
				repo:         repo,
			}
		}
	}
	return &Assembler{repo: repo, services: servicesTasks, logger: l, failures: make([]FailedService, 0)}
}

func (a *Assembler) Do(ctx context.Context) error {
	a.logger.Info("Starting assemblies ...")
	var wg sync.WaitGroup
	fail := make(chan FailedService, 5)
	for _, service := range a.services {
		wg.Add(1)
		go service.Start(ctx, &wg, fail)
	}
	go func() {
		for f := range fail {
			a.failures = append(a.failures, f)
		}
	}()
	wg.Wait()
	a.logger.Info("Assembly completed.")
	return a.reportFailures()
}

func (a *Assembler) reportFailures() error {
	if len(a.failures) == 0 {
		return nil
	}
	report := "Failed:"
	for _, f := range a.failures {
		report += "\n" + f.cluster + " " + f.name
	}
	_, err := fmt.Fprintln(os.Stdout, report)
	if err != nil {
		a.logger.Error("Fail to report failures:", err)
	}
	return errors.New("there were failures during assembly")
}
