package ec2

import (
	"context"
	awsEC2SDK "github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/stretchr/testify/require"
	"infra-tools/ec2scheduler/config"
	"infra-tools/ec2scheduler/tests"
	"testing"
)

func createInstance(id string, tags map[string]string) types.Instance {
	awsTags := make([]types.Tag, 0, len(tags))
	for key, value := range tags {
		key := key
		value := value
		awsTags = append(awsTags, types.Tag{
			Key:   &key,
			Value: &value,
		})
	}
	return types.Instance{
		InstanceId: &id,
		Tags:       awsTags,
		State: &types.InstanceState{
			Code: nil,
			Name: types.InstanceStateNameRunning,
		},
	}
}

func getInstances() map[string]types.Instance {
	m := make(map[string]types.Instance)
	m["i-1"] = createInstance("i-1", map[string]string{
		"Name":   "test-instance1",
		"system": "fleet",
		"group":  "dev",
	})
	m["i-2"] = createInstance("i-2", map[string]string{
		"Name":   "test-instance2",
		"system": "fleet",
		"group":  "autotests",
	})
	m["i-3"] = createInstance("i-3", map[string]string{
		"Name":   "test-instance3",
		"system": "something",
		"group":  "dev",
	})
	m["i-4"] = createInstance("i-4", map[string]string{
		"Name":    "test-instance4",
		"system":  "ecop",
		"cluster": "omw",
	})
	m["i-5"] = createInstance("i-5", map[string]string{
		"Name":   "test-instance5",
		"system": "fleet",
	})
	m["i-6"] = createInstance("i-6", map[string]string{
		"Name": "test-instance6",
	})
	return m
}

func TestEC2(t *testing.T) {
	ec2 := EC2{awsClient: tests.NewAwsEC2Mock(getInstances(), false, false)}

	err := ec2.UpdateInstanceStatus(context.Background(), "i-1", "stop", 10)
	require.Nil(t, err, "update instance status should not fail")

	output, err := ec2.awsClient.DescribeInstances(context.Background(), &awsEC2SDK.DescribeInstancesInput{InstanceIds: []string{"i-1"}})
	require.Nil(t, err, "describe instances should not fail")
	require.Equal(t, types.InstanceStateNameStopped, output.Reservations[0].Instances[0].State.Name, "instance should be stopped")

	err = ec2.UpdateInstanceStatus(context.Background(), "i-9999", "stop", 10)
	require.NotNil(t, err, "update instance status should fail")
}

func TestEC2ControlStopMatchAll(t *testing.T) {
	ec2 := EC2{awsClient: tests.NewAwsEC2Mock(getInstances(), false, false)}

	control := Control{
		instances: make(map[string]*Info),
		registry:  &ec2,
	}

	conf := config.Config{
		Action: "stop",
		Tags: map[string]string{
			"system": "fleet",
			"group":  "dev",
		},
		TagsMatchAll:       true,
		HTTPRequestTimeout: 100,
	}

	control.Start(context.Background(), &conf) // stop requested instances

	output, err := ec2.awsClient.DescribeInstances(context.Background(), &awsEC2SDK.DescribeInstancesInput{})
	require.Nil(t, err, "describe instances should not fail")
	for _, instance := range output.Reservations[0].Instances {
		tags := tagsToMap(instance.Tags)
		if (tags["system"] == "fleet") && (tags["group"] == "dev") {
			require.Equal(t, types.InstanceStateNameStopped, instance.State.Name, "instances with both tags should be stopped")
		} else {
			require.Equal(t, types.InstanceStateNameRunning, instance.State.Name, "other instances should be running")
		}
	}
}

func TestEC2ControlStopMatchAny(t *testing.T) {
	ec2 := EC2{awsClient: tests.NewAwsEC2Mock(getInstances(), false, false)}

	control := Control{
		instances: make(map[string]*Info),
		registry:  &ec2,
	}

	conf := config.Config{
		Action: "stop",
		Tags: map[string]string{
			"system": "fleet",
			"group":  "dev",
		},
		TagsMatchAll:       false,
		HTTPRequestTimeout: 100,
	}

	control.Start(context.Background(), &conf) // stop requested instances

	output, err := ec2.awsClient.DescribeInstances(context.Background(), &awsEC2SDK.DescribeInstancesInput{})
	require.Nil(t, err, "describe instances should not fail")
	for _, instance := range output.Reservations[0].Instances {
		tags := tagsToMap(instance.Tags)
		if (tags["system"] == "fleet") || (tags["group"] == "dev") {
			require.Equal(t, types.InstanceStateNameStopped, instance.State.Name, "instances with either of two tags should be stopped")
		} else {
			require.Equal(t, types.InstanceStateNameRunning, instance.State.Name, "other instances should be running")
		}
	}
}

func TestEC2ControlStopMatchInstanceIds(t *testing.T) {
	ec2 := EC2{awsClient: tests.NewAwsEC2Mock(getInstances(), false, false)}

	control := Control{
		instances: make(map[string]*Info),
		registry:  &ec2,
	}

	conf := config.Config{
		Action: "stop",
		InstanceIds: []string{
			"i-6",
			"i-6",
			"i-4",
		},
		HTTPRequestTimeout: 100,
	}

	control.Start(context.Background(), &conf) // stop requested instances

	output, err := ec2.awsClient.DescribeInstances(context.Background(), &awsEC2SDK.DescribeInstancesInput{})
	require.Nil(t, err, "describe instances should not fail")
	for _, instance := range output.Reservations[0].Instances {
		if (*instance.InstanceId == "i-4") || (*instance.InstanceId == "i-6") {
			require.Equal(t, types.InstanceStateNameStopped, instance.State.Name, "i-4 and i-6 should be stopped")
		} else {
			require.Equal(t, types.InstanceStateNameRunning, instance.State.Name, "other instances should be running")
		}
	}
}

func tagsToMap(tags []types.Tag) map[string]string {
	res := make(map[string]string)
	for _, tag := range tags {
		res[*tag.Key] = *tag.Value
	}
	return res
}
