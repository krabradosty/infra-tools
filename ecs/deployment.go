package ecs

import (
	"context"
	"github.com/Optherium/ecs-deployer/config"
	awsECS "github.com/aws/aws-sdk-go-v2/service/ecs"
	log "github.com/sirupsen/logrus"
)

type DeploymentContext struct {
	State     DeploymentState
	Def       DeploymentDefinition
	AwsClient AwsEcsClient
	Status    DeploymentStatus
	Details   DeploymentDetails
}

type DeploymentDefinition struct {
	FullName    string
	GenericName string
	Cluster     string
}

type DeploymentDetails struct {
	TaskDefRevision string
	TaskArn         string
}

type DeploymentStatus string

const (
	DeploymentStatusPending    DeploymentStatus = "Pending"
	DeploymentStatusInProgress                  = "InProgress"
	DeploymentStatusSuccess                     = "Done"
	DeploymentStatusFailure                     = "Failure"
)

func NewServiceContext(serviceName string, clusterName string, awsClient *awsECS.Client) *DeploymentContext {
	gConf := config.GetConfig()
	var state DeploymentState = &SuccessState{}
	if gConf.Infra.Services[serviceName].Forever {
		state = &UpdateServiceState{Next: state}
	}

	if gConf.Infra.Services[serviceName].Migrations {
		state = &RunDBMigrationsState{Next: &WaitTaskCompletedState{Next: state}}
	}
	state = &RegisterTaskDefinitionState{Next: state}

	return &DeploymentContext{
		State: state,
		Def: DeploymentDefinition{
			FullName:    gConf.Infra.Clusters[clusterName].ServicesPrefix + serviceName,
			Cluster:     clusterName,
			GenericName: serviceName, // name without system prefix
		},
		AwsClient: awsClient,
		Status:    DeploymentStatusPending,
	}
}

func (dc *DeploymentContext) GetName() string {
	return dc.Def.GenericName
}

func (dc *DeploymentContext) GetStatus() DeploymentStatus {
	return dc.Status
}

func (dc *DeploymentContext) Execute(ctx context.Context) {
	log.Debugf("Started execution for deployment %s of cluster %s", dc.Def.FullName, dc.Def.Cluster)
	done := make(chan struct{})
	go execute(ctx, dc, done)

	select {
	case <-done:
		log.Debugf("Completed execution for deployment %s of cluster %s", dc.Def.FullName, dc.Def.Cluster)
		break
	case <-ctx.Done():
		log.Errorf("Timeout of execution for deploment %s of cluster %s", dc.Def.FullName, dc.Def.Cluster)
		dc.State = &FailureState{
			ReasonErr: ctx.Err(),
		}
		dc.Status = DeploymentStatusFailure
		break
	}
	return
}

func execute(ctx context.Context, sc *DeploymentContext, done chan struct{}) {
	sc.Status = DeploymentStatusInProgress
UpdateStateLoop:
	for {
		switch sc.State.(type) {
		case *SuccessState:
			log.Debugf("Service in success state. Terminating.")
			sc.Status = DeploymentStatusSuccess
			break UpdateStateLoop
		case *FailureState:
			log.Debugf("Service in failure state. Terminating.")
			sc.Status = DeploymentStatusFailure
			break UpdateStateLoop
		default:
			sc.State = sc.State.UpdateState(ctx, sc)
			break
		}

	}
	close(done)
}
