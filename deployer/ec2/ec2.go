package ec2

import (
	"context"
	"fmt"
	"github.com/Optherium/ecs-deployer/deployer/config"
	awsConfig "github.com/aws/aws-sdk-go-v2/config"
	awsEC2 "github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/pkg/errors"
	"time"
)

// It allows to change the EC2 status (running, stopped, terminated)
type EC2 struct {
	awsClient *awsEC2.Client
}

func NewRegistry(ctx context.Context) (*EC2, error) {
	gConf := config.GetConfig()

	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HTTPRequestTimeout)*time.Second)
	defer cancel()
	awsConf, err := awsConfig.LoadDefaultConfig(rCtx)
	if err != nil {
		return nil, err
	}
	client := awsEC2.NewFromConfig(awsConf, func(options *awsEC2.Options) {
		options.Region = gConf.Region
		// Note: standard retry is configured by default
	})
	return &EC2{awsClient: client}, nil
}

func (e *EC2) UpdateInstanceStatus(ctx context.Context, id, action string) error {
	gConf := config.GetConfig()
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HTTPRequestTimeout)*time.Second)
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
