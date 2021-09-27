package control

import (
	"context"
	"github.com/Optherium/ecs-deployer/deployer/config"
	"github.com/Optherium/ecs-deployer/deployer/ec2"
	log "github.com/sirupsen/logrus"
	"sync"
)

// Allows to start update of EC2 instances state
type EC2Control struct {
	mutex     sync.RWMutex
	instances map[string]*EC2Info
	registry  *ec2.Registry
}

type EC2Info struct {
	Status EC2InfoStatus
}

type EC2InfoStatus string

const (
	EC2InfoStatusInProgress EC2InfoStatus = "InProgress"
	EC2InfoStatusFailure    EC2InfoStatus = "Failure"
	EC2InfoStatusSuccess    EC2InfoStatus = "Success"
)

func NewEC2Control(ctx context.Context) (*EC2Control, error) {
	registry, err := ec2.NewRegistry(ctx)
	if err != nil {
		return nil, err
	}

	return &EC2Control{
		instances: make(map[string]*EC2Info),
		registry:  registry,
	}, nil
}

func (c *EC2Control) Start(ctx context.Context) string {
	gConf := config.GetConfig()
	var wg sync.WaitGroup
	for _, instanceID := range gConf.EC2.InstanceIds {
		wg.Add(1)

		go func(id string) {
			defer wg.Done()
			c.mutex.Lock()
			c.instances[id] = &EC2Info{Status: EC2InfoStatusInProgress}
			c.mutex.Unlock()

			err := c.registry.UpdateInstanceState(ctx, id, gConf.EC2.Action)
			c.mutex.Lock()
			if err != nil {
				log.Errorf("error occurred during updating ec2 instance %s state: %s.", id, err)
				c.instances[id].Status = EC2InfoStatusFailure
			} else {
				c.instances[id].Status = EC2InfoStatusSuccess
			}
			c.mutex.Unlock()
		}(instanceID)
	}
	wg.Wait()
	return c.BuildReport()
}

func (c *EC2Control) BuildReport() string {
	report := "\t\tEC2 registry\n"
	for name, info := range c.instances {
		report += "\t" + name + ": " + string(info.Status) + "\n"
	}
	return report
}
