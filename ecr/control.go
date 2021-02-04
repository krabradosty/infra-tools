package ecr

import (
	"context"
	"github.com/Optherium/ecs-deployer/config"
	log "github.com/sirupsen/logrus"
	"sync"
)

type RegistryControl struct {
	mutex    sync.RWMutex
	repos    map[string]*RepoInfo
	registry *Registry
}

type RepoInfo struct {
	Status RepoInfoStatus
}

type RepoInfoStatus string

const (
	RepoInfoStatusInProgress RepoInfoStatus = "InProgress"
	RepoInfoStatusFailure                   = "Failure"
	RepoInfoStatusSuccess                   = "Success"
)

func NewRegistryControl() (*RegistryControl, error) {
	r, err := NewRegistry()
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
		go func() {
			c.mutex.Lock()
			c.repos[v] = &RepoInfo{Status: RepoInfoStatusInProgress}
			c.mutex.Unlock()
			err := c.registry.TagImage(v, gConf.Ecr[v].ImageTag, gConf.Ecr[v].NewTag)

			c.mutex.Lock()
			if err != nil {
				log.Errorf("error occurred during tagging repository: %s", v)
				c.repos[v].Status = RepoInfoStatusFailure
			} else {
				c.repos[v].Status = RepoInfoStatusSuccess
			}
			c.mutex.Unlock()

			wg.Done()
		}()
	}
	wg.Wait()
	return c.BuildReport()
}

func (c *RegistryControl) BuildReport() string {
	report := "\t\tRegistry\n"
	for name, info := range c.repos {
		report += "\t" + name + ": " + string(info.Status) + "\n"
	}
	return report
}
