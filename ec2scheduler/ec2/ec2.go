package ec2

import (
	"context"
	"fmt"
	awsConfig "github.com/aws/aws-sdk-go-v2/config"
	awsEC2 "github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"
	"infra-tools/ec2scheduler/config"
	"strings"
	"sync"
	"time"
)

// Control allows starting update of EC2 instances statuses
type Control struct {
	mutex     sync.RWMutex
	instances map[string]*Info
	registry  *EC2
}

type Info struct {
	Status InfoStatus
}

type InfoStatus string

const (
	InfoStatusInProgress InfoStatus = "InProgress"
	InfoStatusFailure    InfoStatus = "Failure"
	InfoStatusSuccess    InfoStatus = "Success"
)

func NewEC2Control(ctx context.Context, conf *config.Config) (*Control, error) {
	registry, err := NewRegistry(ctx, conf.Region, conf.HTTPRequestTimeout)
	if err != nil {
		return nil, err
	}

	return &Control{
		instances: make(map[string]*Info),
		registry:  registry,
	}, nil
}

func (c *Control) Start(ctx context.Context, conf *config.Config) string {
	var wg sync.WaitGroup

	instances := conf.InstanceIds
	if conf.Tags != nil {
		instancesByTags, err := c.registry.getInstancesByTags(ctx, conf.Tags, conf.TagsMatchAll, conf.HTTPRequestTimeout)
		if err != nil {
			log.Errorf("error occurred while getting instances by tags: %v", err)
		} else {
			instances = append(instances, instancesByTags...)
		}
	}

	log.Debugf("Final instance ids: %v", instances)

	for _, instanceID := range instances {
		wg.Add(1)

		go func(id string) {
			defer wg.Done()
			c.mutex.RLock()              // trying to read instance status
			_, exists := c.instances[id] // check uniqueness
			c.mutex.RUnlock()
			if exists {
				log.Debugf("Skipping repeating instance: %s", id)
				return
			}
			c.mutex.Lock() // writing to map
			c.instances[id] = &Info{Status: InfoStatusInProgress}
			c.mutex.Unlock()

			err := c.registry.UpdateInstanceStatus(ctx, id, conf.Action, conf.HTTPRequestTimeout)
			c.mutex.RLock() // reading pointer from map to update status
			if err != nil {
				log.Errorf("error occurred during updating ec2 instance %s state: %s.", id, err)
				c.instances[id].Status = InfoStatusFailure
			} else {
				c.instances[id].Status = InfoStatusSuccess
			}
			c.mutex.RUnlock()
		}(instanceID)
	}
	wg.Wait()
	return c.BuildReport()
}

func (c *Control) BuildReport() string {
	report := "\t\tEC2 registry\n"
	for name, info := range c.instances {
		report += "\t" + name + ": " + string(info.Status) + "\n"
	}
	return report
}

// Runner allows to change the EC2 status (running, stopped, terminated)
type Runner interface {
	StartInstances(context.Context, *awsEC2.StartInstancesInput, ...func(*awsEC2.Options)) (*awsEC2.StartInstancesOutput, error)
	StopInstances(context.Context, *awsEC2.StopInstancesInput, ...func(*awsEC2.Options)) (*awsEC2.StopInstancesOutput, error)
	DescribeInstances(context.Context, *awsEC2.DescribeInstancesInput, ...func(*awsEC2.Options)) (*awsEC2.DescribeInstancesOutput, error)
}

type EC2 struct {
	awsClient Runner
}

func NewRegistry(ctx context.Context, region string, timeout int) (*EC2, error) {
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	awsConf, err := awsConfig.LoadDefaultConfig(rCtx)
	if err != nil {
		return nil, err
	}
	client := awsEC2.NewFromConfig(awsConf, func(options *awsEC2.Options) {
		options.Region = region
		// Note: standard retry is configured by default
	})
	return &EC2{awsClient: client}, nil
}

func (e *EC2) UpdateInstanceStatus(ctx context.Context, id, action string, timeout int) error {
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	switch action {
	case "start":
		output, err := e.awsClient.StartInstances(rCtx, &awsEC2.StartInstancesInput{
			InstanceIds: []string{id},
		})
		if err != nil {
			return err
		}
		if len(output.StartingInstances) != 1 {
			return errors.New("fail to start instance, bad response from AWS")
		}

	case "stop":
		output, err := e.awsClient.StopInstances(rCtx, &awsEC2.StopInstancesInput{
			InstanceIds: []string{id},
		})
		if err != nil {
			return err
		}
		if len(output.StoppingInstances) != 1 {
			return errors.New("fail to stop instance, bad response from AWS")
		}
	default:
		return errors.New(fmt.Sprintf("Unsupported ec2 action %s", action))
	}

	return nil
}

// getInstancesByTags method returns instance ids for tags provided, with regard for if all or any tags should be matched
// does not filter out non-unique occurrences, so it can return repeating ids
func (e *EC2) getInstancesByTags(ctx context.Context, tags map[string]string, matchAll bool, timeout int) ([]string, error) {
	log.Debugf("Getting instances by tags: %v, matching all: %v", tags, matchAll)
	filters := make([]types.Filter, 0, len(tags))

	for tag, value := range tags {
		name := "tag:" + tag
		filters = append(filters, types.Filter{
			Name:   &name,
			Values: strings.Split(value, ","),
		})
	}

	instances := make([]types.Instance, 0)
	if matchAll {
		var err error
		instances, err = e.getInstancesPaginated(ctx, &awsEC2.DescribeInstancesInput{
			Filters: filters,
		}, timeout)
		if err != nil {
			return nil, err
		}
	} else {
		for _, filter := range filters {
			output, err := e.getInstancesPaginated(ctx, &awsEC2.DescribeInstancesInput{
				Filters: []types.Filter{
					filter, // get instances with each filter separately and add them up
				},
			}, timeout)
			if err != nil {
				return nil, err
			}
			instances = append(instances, output...)
		}
	}
	instanceIds := make([]string, 0, len(instances))
	for _, instance := range instances {
		instanceIds = append(instanceIds, *instance.InstanceId)
	}
	return instanceIds, nil
}

// getInstancesPaginated returns slice of all instances by looping through pages if any
func (e *EC2) getInstancesPaginated(ctx context.Context, input *awsEC2.DescribeInstancesInput, timeout int) ([]types.Instance, error) {
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	instances := make([]types.Instance, 0)

	var results int32 = 1000
	input.MaxResults = &results // get max possible results to minimize number of pages and therefore number of requests

	for {
		output, err := e.awsClient.DescribeInstances(rCtx, input)
		if err != nil {
			return nil, err
		}

		for _, reservation := range output.Reservations {
			instances = append(instances, reservation.Instances...)
		}
		if output.NextToken == nil {
			break
		} else {
			input.NextToken = output.NextToken
		}
	}
	return instances, nil
}
