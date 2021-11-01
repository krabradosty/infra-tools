package rpc

import (
	"context"
	"encoding/base64"
	"fmt"
	"github.com/Optherium/ecs-deployer/devenv/config"
	"github.com/Optherium/ecs-deployer/devenv/rpc/controller"
	"github.com/Optherium/ecs-deployer/devenv/rpc/errdetails"
	"github.com/Optherium/ecs-deployer/devenv/state"
	awsEC2SDK "github.com/aws/aws-sdk-go-v2/service/ec2"
	awsEC2SDKTypes "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/jmoiron/sqlx"
	_ "github.com/mwitkow/go-proto-validators" // required to compile proto
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"os"
	"strconv"
)

// server is used to implement helloworld.GreeterServer.
type Controller struct {
	controller.UnimplementedControllerServer
	instancesDB *state.Instances
	engineersDB *state.Engineers
	logger      *zap.SugaredLogger
	shutdown    chan os.Signal
	awsEC2      EC2Runner
	ec2Conf     config.EC2Config
	engConf     config.EngineerConfig
}

type EC2Runner interface {
	RunInstances(context.Context, *awsEC2SDK.RunInstancesInput, ...func(*awsEC2SDK.Options)) (*awsEC2SDK.RunInstancesOutput, error)
	TerminateInstances(context.Context, *awsEC2SDK.TerminateInstancesInput, ...func(*awsEC2SDK.Options)) (*awsEC2SDK.TerminateInstancesOutput, error)
}

func NewController(db *sqlx.DB, l *zap.SugaredLogger, sd chan os.Signal, sdk EC2Runner, ec2c config.EC2Config, engConf config.EngineerConfig) *Controller {
	return &Controller{
		instancesDB: state.NewInstances(l.With("submodule", "db_engineers"), db),
		engineersDB: state.NewEngineers(l.With("submodule", "db_instances"), db),
		shutdown:    sd,
		logger:      l,
		awsEC2:      sdk,
		ec2Conf:     ec2c,
		engConf:     engConf,
	}
}

func (c *Controller) LaunchInstance(ctx context.Context, req *controller.LaunchRequest) (*controller.LaunchReply, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	c.logger.Debugf("Got LaunchInstance request, meta: %v", md)
	err := req.Validate()
	if err != nil {
		return nil, err
	}
	engID, err := c.authenticate(ctx, req.GetIdentity())
	if err != nil {
		return nil, err
	}

	count, err := c.instancesDB.CountRunning(ctx, engID)
	if err != nil {
		c.logger.Error("Fail to count instances in database", err)
		return nil, status.New(codes.Internal, "internal error").Err()
	}
	if count >= c.engConf.InstanceLimit {
		s := status.New(codes.ResourceExhausted, "exceeded limit of running instances")
		sd, err := s.WithDetails(&errdetails.QuotaFailure{Violations: []*errdetails.QuotaFailure_Violation{
			{Subject: "instance_number", Description: "limit is " + strconv.Itoa(c.engConf.InstanceLimit)},
		}})
		if err != nil {
			c.logger.Error("Fail to add details to grpc status", err)
			return nil, s.Err()
		}
		return nil, sd.Err()
	}

	instName := req.GetName()
	instID, err := c.instancesDB.Init(ctx, instName, engID)
	if err != nil {
		c.logger.Error("Fail to init instance in database", err)
		return nil, status.New(codes.Internal, "internal error").Err()
	}
	var num int32 = 1
	nameTag := "Name"
	tags := []awsEC2SDKTypes.Tag{
		{Key: &nameTag, Value: &instName},
	}
	for k, v := range c.ec2Conf.Tags {
		key := k
		value := v
		tags = append(tags, awsEC2SDKTypes.Tag{Key: &key, Value: &value})
	}
	if identity := req.GetIdentity(); identity != nil {
		if publicKey := identity.GetPublickey(); publicKey != "" {
			c.ec2Conf.UserData += fmt.Sprintf("echo \"%s\" >> /home/ubuntu/.ssh/authorized_keys\n", publicKey)
		}
	}
	userData := base64.StdEncoding.EncodeToString([]byte(c.ec2Conf.UserData))
	out, err := c.awsEC2.RunInstances(ctx, &awsEC2SDK.RunInstancesInput{
		MaxCount: &num,
		MinCount: &num,
		IamInstanceProfile: &awsEC2SDKTypes.IamInstanceProfileSpecification{
			Arn: &c.ec2Conf.IAM,
		},
		ImageId:          &c.ec2Conf.AMI,
		InstanceType:     awsEC2SDKTypes.InstanceType(c.ec2Conf.Type),
		KeyName:          &c.ec2Conf.KeyName,
		SecurityGroupIds: c.ec2Conf.SG,
		SubnetId:         &c.ec2Conf.Subnets[0],
		TagSpecifications: []awsEC2SDKTypes.TagSpecification{
			{
				ResourceType: awsEC2SDKTypes.ResourceTypeInstance,
				Tags:         tags,
			},
		},
		UserData: &userData,
	})
	if err != nil {
		c.logger.Error("Fail to RunInstances in AWS", err)
		c.failInstance(ctx, instID)
		return nil, status.New(codes.Internal, "internal error").Err()
	}
	if len(out.Instances) != 1 {
		c.logger.Errorf("Unxecpected answer for RunInstances: got response with %d instances", len(out.Instances))
		c.failInstance(ctx, instID)
		st := status.New(codes.Internal, "internal error")
		return nil, st.Err()
	}
	privIP := *out.Instances[0].PrivateIpAddress
	awsID := *out.Instances[0].InstanceId
	err = c.instancesDB.AddDetails(ctx, instID, awsID, privIP)
	if err != nil {
		c.logger.Error("Fail to add details for launched instance")
		c.failInstance(ctx, instID)
		return nil, status.New(codes.Internal, "internal error").Err()
	}
	return &controller.LaunchReply{Name: req.Name, Ip: privIP, Id: strconv.Itoa(instID)}, nil
}

func (c *Controller) TerminateInstance(ctx context.Context, req *controller.TerminateRequest) (*controller.TerminateReply, error) {
	c.logger.Debugf("Got TerminateInstance request")
	err := req.Validate()
	if err != nil {
		return nil, err
	}
	_, err = c.authenticate(ctx, req.GetIdentity())
	if err != nil {
		return nil, err
	}

	instID, err := strconv.Atoi(req.GetId())
	if err != nil {
		c.logger.Debug("Bad instance id:", req.GetId())
		return nil, status.New(codes.InvalidArgument, "bad request").Err()
	}
	info, err := c.instancesDB.Get(ctx, instID)
	if err != nil {
		c.logger.Error("Fail to get information about instance", err)
		return nil, err
	}

	out, err := c.awsEC2.TerminateInstances(ctx, &awsEC2SDK.TerminateInstancesInput{
		InstanceIds: []string{info.AwsID.String},
	})
	if err != nil {
		c.logger.Error("Fail to terminate instance in aws ", err)
		c.failInstance(ctx, instID)
		return nil, err
	}
	if len(out.TerminatingInstances) != 1 {
		c.logger.Error("Fail to terminate instance, bad answer from aws. Number of terminated instances: ", len(out.TerminatingInstances))
		c.failInstance(ctx, instID)
		return nil, err
	}

	err = c.instancesDB.UpdateState(ctx, instID, "terminated")
	if err != nil {
		c.logger.Error("Fail to update state of terminated instance", err)
	}
	return new(controller.TerminateReply), nil
}

func (c *Controller) ListInstances(ctx context.Context, req *controller.ListRequest) (*controller.ListReply, error) {
	c.logger.Debugf("Got ListInstances request")
	err := req.Validate()
	if err != nil {
		return nil, err
	}
	id, err := c.authenticate(ctx, req.GetIdentity())
	if err != nil {
		return nil, err
	}
	list, err := c.instancesDB.List(ctx, id)
	if err != nil {
		c.logger.Error("Fail to list instances", err)
		return nil, err
	}
	res := &controller.ListReply{
		Instances: make([]*controller.InstanceInfo, 0),
	}
	for _, v := range list {
		res.Instances = append(res.Instances, &controller.InstanceInfo{
			Id:    v.ID,
			Name:  v.Name,
			AwsID: v.AwsID.String,
			Ip:    v.PrivateIP.String,
			Owner: v.OwnerEmail,
			State: v.State,
		})
	}
	return res, nil
}

func (c *Controller) GracefulShutdown(ctx context.Context) error {
	// TODO
	return nil
}

func (c *Controller) authenticate(ctx context.Context, identity *controller.EngineerIdentity) (int, error) {
	id, err := c.engineersDB.Authenticate(ctx, identity.Email, identity.Secret)
	if err != nil {
		c.logger.Debug("Fail to authenticate engineer")
		return id, err
	}
	if id == -1 {
		return id, status.New(codes.Unauthenticated, "authentication failed").Err()
	}
	return id, nil
}

func (c *Controller) failInstance(ctx context.Context, instID int) {
	dbErr := c.instancesDB.UpdateState(ctx, instID, "failed")
	if dbErr != nil {
		c.logger.Error("Fail to update instance state to failed: ", instID, dbErr)
	}
}
