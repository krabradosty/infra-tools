package dep

import (
	"context"
	"errors"
	"fmt"
	awsECS "github.com/aws/aws-sdk-go-v2/service/ecs"
	awsECSTypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	log "github.com/sirupsen/logrus"
	"infra-tools/deployer/config"
	"infra-tools/foundation/aws"
	"strings"
	"time"
)

const MaxConcurrentECSUpdates = 5

var ErrECSNoResources = errors.New("ecs no resources available")

type LaunchECSTaskData struct {
	clusterName string
	serviceName string
	serviceKey  string
	migrateCmd  []string
	envs        []awsECSTypes.KeyValuePair
}

func LaunchECSTask(ctx context.Context, ecsClient aws.EcsClient, data LaunchECSTaskData) (string, error) {
	gConf := config.GetConfig()
	fullName := gConf.Infra.Clusters[data.clusterName].ServicesPrefix + data.serviceName
	startedBy := "ecs-deployer"
	serviceInfo, ok := gConf.Infra.Services[data.serviceKey]
	if !ok {
		return "", errors.New("no service data for " + data.serviceKey)
	}
	containerName := serviceInfo.ContainerName
	count := int32(1)
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HTTPRequestTimeout)*time.Second)
	defer cancel()

	var networkConfiguration *awsECSTypes.NetworkConfiguration
	if gConf.Infra.Clusters[data.clusterName].Mode == awsECSTypes.LaunchTypeFargate {
		networkConfiguration = &awsECSTypes.NetworkConfiguration{
			AwsvpcConfiguration: &awsECSTypes.AwsVpcConfiguration{
				Subnets:        gConf.Infra.Clusters[data.clusterName].Subnets,
				SecurityGroups: gConf.Infra.Clusters[data.clusterName].SecurityGroups,
			},
		}
	}
	overrides := make([]awsECSTypes.ContainerOverride, 0)
	if data.migrateCmd != nil || data.envs != nil {
		co := awsECSTypes.ContainerOverride{Name: &containerName, Command: data.migrateCmd, Environment: data.envs}
		overrides = append(overrides, co)
	}
	output, err := ecsClient.RunTask(rCtx, &awsECS.RunTaskInput{
		Cluster:              &data.clusterName,
		TaskDefinition:       &fullName,
		Count:                &count,
		EnableECSManagedTags: true,
		LaunchType:           gConf.Infra.Clusters[data.clusterName].Mode,
		PropagateTags:        awsECSTypes.PropagateTagsTaskDefinition,
		StartedBy:            &startedBy,
		Overrides: &awsECSTypes.TaskOverride{
			ContainerOverrides: overrides,
		},
		NetworkConfiguration: networkConfiguration,
	})

	if err != nil {
		return "", fmt.Errorf("err launch ecs task: %w", err)
	}
	for _, failure := range output.Failures {
		// if at least one failure was because of lack of resources then retry after a delay
		if strings.HasPrefix(*failure.Reason, "RESOURCE:") {
			return "", ErrECSNoResources
		}
	}
	if len(output.Tasks) == 0 {
		return "", errors.New("ecs task no data")
	}
	taskArn := *output.Tasks[0].TaskArn
	return taskArn, nil
}

type CheckECSTaskData struct {
	clusterName string
	serviceKey  string
	taskArn     string
}

func CheckECSTask(ctx context.Context, ecsClient aws.EcsClient, data CheckECSTaskData) (bool, error) { //nolint:interfacer
	gConf := config.GetConfig()
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HTTPRequestTimeout)*time.Second)
	defer cancel()
	output, err := ecsClient.DescribeTasks(rCtx, &awsECS.DescribeTasksInput{
		Cluster: &data.clusterName,
		Tasks:   []string{data.taskArn},
	})
	if err != nil {
		return false, fmt.Errorf("fail to describe task: %w", err)
	}
	if len(output.Tasks) == 0 {
		return false, errors.New("empty task data: %w")
	}
	if *output.Tasks[0].LastStatus != "STOPPED" {
		return false, nil
	}
	var containerInfo awsECSTypes.Container
	for _, container := range output.Tasks[0].Containers {
		if *container.Name == gConf.Infra.Services[data.serviceKey].ContainerName {
			containerInfo = container
			break
		}
	}
	// it happens when no container was found
	if containerInfo.Name == nil {
		return false, errors.New("no container data in ecs task")
	}
	// happens when task failed to start
	if containerInfo.ExitCode == nil {
		return false, errors.New("ecs task failed to start")
	}
	// task terminated with error
	if *containerInfo.ExitCode != 0 {
		return true, errors.New("task terminated with non zero code")
	}
	return true, nil
}

func IsECSClusterEnabled(ctx context.Context, ecsClient aws.EcsClient, cluster string) (bool, error) {
	gConf := config.GetConfig()
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HTTPRequestTimeout)*time.Second)
	defer cancel()
	res, err := ecsClient.DescribeClusters(rCtx, &awsECS.DescribeClustersInput{
		Clusters: []string{
			cluster,
		},
		Include: []awsECSTypes.ClusterField{
			awsECSTypes.ClusterFieldTags,
		},
	})
	if err != nil {
		return false, err
	} else if len(res.Clusters) != 1 {
		return false, fmt.Errorf("invalid response from aws, len of Clusters should be 1, not %d", len(res.Clusters))
	}

	for _, tag := range res.Clusters[0].Tags {
		if strings.ToLower(*tag.Key) == "enabled" && *tag.Value == "false" {
			return false, nil
		}
	}
	return true, nil
}

// GetTaskDefinitionIfExists checks if task definition exists and returns
// - task definition if it exists, nil if it does not and skipMissing is true
// - error if task definition does not exist and skipMissing is false
// - error if an unexpected error happened
func GetTaskDefinitionIfExists(ctx context.Context, ecsClient aws.EcsClient, name string, skipMissing bool) (*awsECS.DescribeTaskDefinitionOutput, error) {
	gConf := config.GetConfig()
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HTTPRequestTimeout)*time.Second)
	defer cancel()
	outputDescribe, err := ecsClient.DescribeTaskDefinition(rCtx, &awsECS.DescribeTaskDefinitionInput{
		TaskDefinition: &name,
		Include:        []awsECSTypes.TaskDefinitionField{awsECSTypes.TaskDefinitionFieldTags},
	})
	if err != nil {
		// pretty sure that's the best we can do with detecting that the task definition was missing
		// there aren't many errors when describing task definition either way
		var ecsClientErr *awsECSTypes.ClientException
		if errors.As(err, &ecsClientErr) && skipMissing {
			log.Debugf("Task definition for service %s does not exist, skipping", name)
			return nil, nil
		}
		log.Errorf("Errors occurred during describing task definition for service %s. Error: %s", name, err)
		return nil, err
	}
	return outputDescribe, nil
}

// ECSConcurrencyLimiter is responsible for limiting the number of concurrent tasks working with ECS API
type ECSConcurrencyLimiter struct {
	pool chan struct{}
}

func NewECSConcurrencyLimiter() *ECSConcurrencyLimiter {
	p := make(chan struct{}, MaxConcurrentECSUpdates)
	for i := 0; i < MaxConcurrentECSUpdates; i++ {
		p <- struct{}{}
	}
	return &ECSConcurrencyLimiter{pool: p}
}

// Request is a blocking operation. If pool is empty, then need to wait other goroutines return resources to pool (via Done)
func (l *ECSConcurrencyLimiter) Request() {
	<-l.pool
}

// Done is supposed to be invoked only after Request, so it should never block the execution
func (l *ECSConcurrencyLimiter) Done() {
	select {
	case l.pool <- struct{}{}:
		return
	default:
		// if pool is full, do nothing
		return
	}
}
