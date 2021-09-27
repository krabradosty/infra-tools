package control

import (
	"context"
	"github.com/Optherium/ecs-deployer/deployer/config"
	"github.com/Optherium/ecs-deployer/deployer/ecr"
	log "github.com/sirupsen/logrus"
	"sync"
)

// Allows to start tagging images in ECR
type RegistryControl struct {
	mutex    sync.RWMutex
	repos    map[string]*RepoInfo
	registry *ecr.Registry
}

type RepoInfo struct {
	Status RepoInfoStatus
}

type RepoInfoStatus string

const (
	RepoInfoStatusInProgress RepoInfoStatus = "InProgress"
	RepoInfoStatusFailure    RepoInfoStatus = "Failure"
	RepoInfoStatusSuccess    RepoInfoStatus = "Success"
)

func NewRegistryControl(ctx context.Context) (*RegistryControl, error) {
	r, err := ecr.NewRegistry(ctx)
	if err != nil {
		return nil, err
	}
	return &RegistryControl{
		repos:    make(map[string]*RepoInfo),
		registry: r,
	}, nil
}

func (c *RegistryControl) Start(ctx context.Context) string {
	gConf := config.GetConfig()
	repoNames := make([]string, 0, len(gConf.Ecr))
	for k := range gConf.Ecr {
		repoNames = append(repoNames, k)
	}

	var wg sync.WaitGroup
	for _, v := range repoNames {
		wg.Add(1)
		go func(name string) {
			c.mutex.Lock()
			c.repos[name] = &RepoInfo{Status: RepoInfoStatusInProgress}
			c.mutex.Unlock()
			err := c.registry.TagImage(ctx, name, gConf.Ecr[name].ImageTag, gConf.Ecr[name].NewTag)

			c.mutex.Lock()
			if err != nil {
				log.Errorf("error occurred during tagging repository: %s.", name)
				log.Error(err)
				c.repos[name].Status = RepoInfoStatusFailure
			} else {
				c.repos[name].Status = RepoInfoStatusSuccess
			}
			c.mutex.Unlock()

			wg.Done()
		}(v)
	}
	wg.Wait()
	return c.BuildReport()
}

func (c *RegistryControl) BuildReport() string {
	report := "\t\tECR registry\n"
	for name, info := range c.repos {
		report += "\t" + name + ": " + string(info.Status) + "\n"
	}
	return report
}
