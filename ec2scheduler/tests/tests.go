package tests

import (
	"context"
	awsEC2SDK "github.com/aws/aws-sdk-go-v2/service/ec2"
	awsEC2SDKTypes "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/pkg/errors"
	"strings"
)

func NewAwsEC2Mock(instances map[string]awsEC2SDKTypes.Instance, startInstancesError, stopInstancesError bool) *AwsEC2ClientMock {
	return &AwsEC2ClientMock{
		startInstancesAlwaysError: startInstancesError,
		stopInstancesAlwaysError:  stopInstancesError,
		instances:                 instances,
	}
}

type AwsEC2ClientMock struct {
	startInstancesAlwaysError bool
	stopInstancesAlwaysError  bool
	instances                 map[string]awsEC2SDKTypes.Instance
}

func (m *AwsEC2ClientMock) StopInstances(_ context.Context, in *awsEC2SDK.StopInstancesInput, _ ...func(*awsEC2SDK.Options)) (*awsEC2SDK.StopInstancesOutput, error) {
	if m.stopInstancesAlwaysError {
		return nil, errors.New("fake transient error")
	}
	awsID := in.InstanceIds[0]
	instance, ok := m.instances[awsID]
	if !ok {
		return nil, errors.New("fake instance doesn't exist")
	}
	instance.State.Name = awsEC2SDKTypes.InstanceStateNameStopped // don't change code as it is not used in tests
	return &awsEC2SDK.StopInstancesOutput{
		StoppingInstances: []awsEC2SDKTypes.InstanceStateChange{
			{InstanceId: &awsID},
		},
	}, nil
}

func (m *AwsEC2ClientMock) StartInstances(_ context.Context, in *awsEC2SDK.StartInstancesInput, _ ...func(*awsEC2SDK.Options)) (*awsEC2SDK.StartInstancesOutput, error) {
	if m.startInstancesAlwaysError {
		return nil, errors.New("fake transient error")
	}
	awsID := in.InstanceIds[0]
	instance, ok := m.instances[awsID]
	if !ok {
		return nil, errors.New("fake instance doesn't exist")
	}
	instance.State.Name = awsEC2SDKTypes.InstanceStateNameRunning // don't change code as it is not used in tests
	return &awsEC2SDK.StartInstancesOutput{
		StartingInstances: []awsEC2SDKTypes.InstanceStateChange{
			{InstanceId: &awsID},
		},
	}, nil
}

func (m *AwsEC2ClientMock) DescribeInstances(_ context.Context, in *awsEC2SDK.DescribeInstancesInput, _ ...func(*awsEC2SDK.Options)) (*awsEC2SDK.DescribeInstancesOutput, error) {
	instances := make([]awsEC2SDKTypes.Instance, 0)
	if in.InstanceIds != nil {
		for _, id := range in.InstanceIds {
			if instance, ok := m.instances[id]; ok {
				instances = append(instances, instance)
			}
		}
	} else {
		for _, instance := range m.instances {
			instances = append(instances, instance)
		}
	}

	for _, filter := range in.Filters {
		if strings.HasPrefix(*filter.Name, "tag:") {
			tag := strings.TrimPrefix(*filter.Name, "tag:")
			instances = selectByTag(instances, tag, filter.Values)
		}
	}
	return &awsEC2SDK.DescribeInstancesOutput{Reservations: []awsEC2SDKTypes.Reservation{
		{
			Instances: instances,
		},
	}}, nil
}

func selectByTag(instances []awsEC2SDKTypes.Instance, tag string, values []string) []awsEC2SDKTypes.Instance {
	filtered := make([]awsEC2SDKTypes.Instance, 0)
	for _, instance := range instances {
		for _, instanceTag := range instance.Tags {
			if (*instanceTag.Key == tag) && (stringIncludes(values, *instanceTag.Value)) {
				filtered = append(filtered, instance)
				break
			}
		}
	}
	return filtered
}

func stringIncludes(s []string, el string) bool {
	for _, i := range s {
		if i == el {
			return true
		}
	}
	return false
}
