package main

import (
	"context"
	"github.com/Optherium/ecs-deployer/config"
	"github.com/Optherium/ecs-deployer/ecs"
	"github.com/aws/aws-sdk-go-v2/aws"
	awsConfig "github.com/aws/aws-sdk-go-v2/config"
	awsECS "github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/ecs/types"
	awsECSTypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"log"
	"strings"
	"sync"
	"time"
)

func main() {
	conf := config.InitConfig("./")
	control := ecs.NewDeployControl()
	clusterNames := make([]string, len(conf.Clusters))
	for k := range conf.Clusters {
		clusterNames = append(clusterNames, k)
	}
	control.Start(clusterNames)
	log.Println("Deploy completed")
	//var wg sync.WaitGroup
	//for k := range conf.Clusters {
	//	wg.Add(1)
	//	UpdateService(k, &wg)
	//}
	//wg.Wait()
}

func ListTaskDefinitionFamilies(name string, wg *sync.WaitGroup)  {
	defer wg.Done()
	awsConf, err := awsConfig.LoadDefaultConfig(context.TODO())
	if err != nil {
		log.Println(err)
	}
	client := awsECS.NewFromConfig(awsConf, func(options *awsECS.Options) {
		options.Region = "eu-west-1"
	})
	max := int32(10)
	output, err := client.ListTaskDefinitionFamilies(context.TODO(), &awsECS.ListTaskDefinitionFamiliesInput{MaxResults: &max})
	if err != nil {
		log.Println("errors occurred: ", err)
	}
	log.Println(output.Families)
}

func DescribeTask(name string, wg *sync.WaitGroup) {
	defer wg.Done()
	awsConf, err := awsConfig.LoadDefaultConfig(context.TODO())
	if err != nil {
		log.Println(err)
	}
	client := awsECS.NewFromConfig(awsConf, func(options *awsECS.Options) {
		options.Region = "eu-west-1"
	})
	output, err := client.DescribeTasks(context.TODO(), &awsECS.DescribeTasksInput{
		Cluster: &name, Tasks: []string{"arn:aws:ecs:eu-west-1:381432494051:task/test-logging/11897484dddc494cba65d06ab3475c25"},
	})
	if err != nil {
		log.Println("errors occurred: ", err)
	}
	log.Println(*output.Tasks[0].LastStatus)
	//log.Println(*output.Tasks[0].Containers[0].ExitCode)
	log.Println(*output.Tasks[0].StoppedReason)
}

func UpdateService(name string, wg *sync.WaitGroup) {
	defer wg.Done()
	awsConf, err := awsConfig.LoadDefaultConfig(context.TODO())
	if err != nil {
		log.Println(err)
	}
	client := awsECS.NewFromConfig(awsConf, func(options *awsECS.Options) {
		options.Region = "eu-west-1"
		options.ClientLogMode = aws.LogRetries
	})
	service := "channel-listener"
	log.Print("Inited")
	time.Sleep(5 * time.Second)
	log.Print("First attempt")
	output, err := client.UpdateService(context.TODO(), &awsECS.UpdateServiceInput{
		Cluster: &name,
		Service: &service,
		TaskDefinition: &service,
	})
	if err != nil {
		log.Println("errors occurred: ", err)
	}
	log.Println(*output.Service.Status)
}

func RunTask(name string, wg *sync.WaitGroup) {
	defer wg.Done()
	awsConf, err := awsConfig.LoadDefaultConfig(context.TODO())
	if err != nil {
		log.Println(err)
	}
	client := awsECS.NewFromConfig(awsConf, func(options *awsECS.Options) {
		options.Region = "eu-west-1"
	})
	taskDefFamily := "channel-listener"
	startedBy := "ecs-deployer"
	count := int32(1)
	output, err := client.RunTask(context.TODO(), &awsECS.RunTaskInput{
		Cluster: &name,
		TaskDefinition: &taskDefFamily,
		Count: &count,
		EnableECSManagedTags: true,
		LaunchType: awsECSTypes.LaunchTypeFargate,
		PropagateTags: awsECSTypes.PropagateTagsTaskDefinition,
		StartedBy: &startedBy,
		//PlacementStrategy: []awsECSTypes.PlacementStrategy{
		//	{Type: awsECSTypes.PlacementStrategyTypeRandom},
		//},
		Overrides: &awsECSTypes.TaskOverride{
			ContainerOverrides: []awsECSTypes.ContainerOverride{
				{
					Command: []string{
						"migrate",
					},
					Name: &taskDefFamily,
				},
			},
		},
		NetworkConfiguration: &awsECSTypes.NetworkConfiguration{
			AwsvpcConfiguration: &awsECSTypes.AwsVpcConfiguration{
				Subnets: []string{
					"subnet-e28792ab",
				},
				SecurityGroups: []string{
					"sg-07b3c57a6b63a0ccc",
				},
			},
		},
	})
	if err != nil {
		log.Println("errors occurred: ", err)
	}
	log.Println(*output.Tasks[0].TaskArn)
}

func RegisterTaskDefinition(name string, wg *sync.WaitGroup) {
	defer wg.Done()
	awsConf, err := awsConfig.LoadDefaultConfig(context.TODO())
	if err != nil {
		log.Println(err)
		return
	}
	client := awsECS.NewFromConfig(awsConf, func(options *awsECS.Options) {
		options.Region = "eu-west-1"
	})
	taskDefFamily := "channel-listener"
	outputDescribe, err := client.DescribeTaskDefinition(context.TODO(), &awsECS.DescribeTaskDefinitionInput{
		TaskDefinition: &taskDefFamily,
		Include: []types.TaskDefinitionField{types.TaskDefinitionFieldTags},
	})
	if err != nil {
		log.Println(err)
		return
	}
	log.Println("tags:", outputDescribe.Tags)
	image := outputDescribe.TaskDefinition.ContainerDefinitions[0].Image
	splitted := strings.Split(*image, ":")
	newImage := splitted[0] + ":test3"
	outputDescribe.TaskDefinition.ContainerDefinitions[0].Image = &newImage
	registerTaskDefInput := &awsECS.RegisterTaskDefinitionInput{
		ContainerDefinitions: outputDescribe.TaskDefinition.ContainerDefinitions,
		Family: &taskDefFamily,
		Cpu: outputDescribe.TaskDefinition.Cpu,
		ExecutionRoleArn: outputDescribe.TaskDefinition.ExecutionRoleArn,
		InferenceAccelerators: outputDescribe.TaskDefinition.InferenceAccelerators,
		IpcMode: outputDescribe.TaskDefinition.IpcMode,
		Memory: outputDescribe.TaskDefinition.Memory,
		NetworkMode: outputDescribe.TaskDefinition.NetworkMode,
		PidMode: outputDescribe.TaskDefinition.PidMode,
		PlacementConstraints: outputDescribe.TaskDefinition.PlacementConstraints,
		ProxyConfiguration: outputDescribe.TaskDefinition.ProxyConfiguration,
		RequiresCompatibilities: outputDescribe.TaskDefinition.RequiresCompatibilities,
		Tags: outputDescribe.Tags,
		TaskRoleArn: outputDescribe.TaskDefinition.TaskRoleArn,
		Volumes: outputDescribe.TaskDefinition.Volumes,
	}

	output, err := client.RegisterTaskDefinition(context.TODO(), registerTaskDefInput)
	if err != nil {
		log.Println("errors occurred: ", err)
	}
	log.Println(output.TaskDefinition.Revision)
}