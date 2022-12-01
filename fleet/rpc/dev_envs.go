package rpc

import (
	"bytes"
	"context"
	"fmt"
	awsEC2SDK "github.com/aws/aws-sdk-go-v2/service/ec2"
	awsEC2SDKTypes "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelCodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/exp/slices"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"infra-tools/fleet/env"
	"infra-tools/fleet/state"
	"infra-tools/foundation/log"
	"infra-tools/proto/fleet/rpc/controller"
	"infra-tools/proto/fleet/rpc/errdetails"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

func (c *Controller) LaunchInstance(ctx context.Context, req *controller.LaunchRequest) (*controller.LaunchReply, error) {
	logger := log.EnrichWithTrace(ctx, c.logger).With("user_email", req.Identity.Email)
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(attribute.String("user_email", req.Identity.Email))

	md, _ := metadata.FromIncomingContext(ctx)
	logger.Debugw("Got LaunchInstance request", "meta", md)
	err := req.Validate()
	if err != nil {
		span.AddEvent("validation failed")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, status.New(codes.InvalidArgument, err.Error()).Err()
	}
	engID, err := c.authenticate(ctx, req.GetIdentity())
	if err != nil {
		span.AddEvent("authentication failed")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, err
	}
	span.SetAttributes(attribute.Int("user_id", engID))

	count, err := c.devEnvInstancesDB.CountRunning(ctx, engID)
	if err != nil {
		span.AddEvent("fail to count instances")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		logger.Error("Fail to count instances in database", err)
		return nil, status.New(codes.Internal, "internal error").Err()
	}
	if count >= c.devEnvConfig.Engineer.InstanceLimit {
		s := status.New(codes.ResourceExhausted, "exceeded limit of running instances")
		sd, err := s.WithDetails(&errdetails.QuotaFailure{Violations: []*errdetails.QuotaFailure_Violation{
			{Subject: "instance_number", Description: "limit is " + strconv.Itoa(c.devEnvConfig.Engineer.InstanceLimit)},
		}})
		span.AddEvent("instance limit exceeded")
		span.SetStatus(otelCodes.Ok, "limit exceeded")
		if err != nil {
			span.AddEvent("fail to add details")
			logger.Error("Fail to add details to grpc status", err)
			return nil, s.Err()
		}
		return nil, sd.Err()
	}

	instName := req.GetName()
	instID, err := c.devEnvInstancesDB.Init(ctx, instName, engID)
	if err != nil {
		span.AddEvent("fail to init instance")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		logger.Error("Fail to init instance in database", err)
		return nil, status.New(codes.Internal, "internal error").Err()
	}

	var num int32 = 1
	tags := c.devEnvConfig.EC2.Tags
	tags["Name"] = "fleet-dev-" + instName
	tags["fleet.owner"] = req.GetIdentity().Email
	tags["group"] = "dev"
	var awsTags []awsEC2SDKTypes.Tag
	for k, v := range c.devEnvConfig.EC2.Tags {
		key := k
		value := v
		awsTags = append(awsTags, awsEC2SDKTypes.Tag{Key: &key, Value: &value})
	}

	msReq := req.GetMicroservices()

	var provider string
	if msReq.GetProvider() != "" {
		provider = strings.ToUpper(msReq.GetProvider())
	} else {
		provider = "PQ"
	}

	templateData := env.TemplateData{
		SSHKey:      req.GetIdentity().GetPublicKey(),
		Mode:        msReq.GetMode(),
		InstanceID:  strconv.Itoa(instID),
		NotifyToken: c.devEnvConfig.Readiness.ReadinessToken,
		Provider:    provider,
	}
	userData, err := c.envBuilder.RenderUserData(ctx, c.devEnvConfig.EC2.UserData, &templateData, msReq, req.GetWebApp())
	if err != nil {
		span.AddEvent("fail to render user data")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		logger.Error("Fail to render user data for ec2 instance", err)
		return nil, status.New(codes.Internal, "internal error").Err()
	}

	ec2Ctx, ec2Span := otel.Tracer("fleet").Start(ctx, "aws.ec2.runInstance")
	instanceType := req.GetType()
	if len(instanceType) == 0 {
		instanceType = c.devEnvConfig.EC2.Type
	}

	out, err := c.intEC2Runner.RunInstances(ec2Ctx, &awsEC2SDK.RunInstancesInput{
		MaxCount: &num,
		MinCount: &num,
		IamInstanceProfile: &awsEC2SDKTypes.IamInstanceProfileSpecification{
			Arn: &c.devEnvConfig.EC2.IAM,
		},
		ImageId:          &c.devEnvConfig.EC2.AMI,
		InstanceType:     awsEC2SDKTypes.InstanceType(instanceType),
		KeyName:          &c.devEnvConfig.EC2.KeyName,
		SecurityGroupIds: c.devEnvConfig.EC2.SG,
		SubnetId:         &c.devEnvConfig.EC2.Subnets[0],
		TagSpecifications: []awsEC2SDKTypes.TagSpecification{
			{
				ResourceType: awsEC2SDKTypes.ResourceTypeInstance,
				Tags:         awsTags,
			},
		},
		UserData: &userData,
	})
	if err != nil {
		ec2Span.AddEvent("fail to run instance")
		ec2Span.RecordError(err)
		ec2Span.SetStatus(otelCodes.Error, "fail")
		logger.Error("Fail to RunInstances in AWS", err)
		c.failInstance(ec2Ctx, instID)
		ec2Span.End()
		return nil, status.New(codes.Internal, "internal error").Err()
	}
	if len(out.Instances) != 1 {
		ec2Span.AddEvent("unexpected answer for RunInstance")
		ec2Span.SetStatus(otelCodes.Error, "fail")
		logger.Errorf("Unxecpected answer for RunInstances: got response with %d instances", len(out.Instances))
		c.failInstance(ec2Ctx, instID)
		ec2Span.End()
		st := status.New(codes.Internal, "internal error")
		return nil, st.Err()
	}
	ec2Span.SetStatus(otelCodes.Ok, "success")
	ec2Span.End()

	privIP := *out.Instances[0].PrivateIpAddress
	awsID := *out.Instances[0].InstanceId
	err = c.devEnvInstancesDB.AddDetails(ctx, instID, awsID, privIP)
	if err != nil {
		logger.Error("Fail to add details for launched instance")
		c.failInstance(ctx, instID)
		span.AddEvent("fail to add details for instance")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, status.New(codes.Internal, "internal error").Err()
	}

	span.SetStatus(otelCodes.Ok, "success")
	return &controller.LaunchReply{Name: req.Name, Ip: privIP, Id: strconv.Itoa(instID)}, nil
}

func (c *Controller) ChangeInstanceState(ctx context.Context, req *controller.ChangeInstanceStateRequest) (*controller.ChangeInstanceStateReply, error) {
	logger := log.EnrichWithTrace(ctx, c.logger).With("user_email", req.Identity.Email)
	logger.Debugf("Got ChangeInstanceState request with action %s", req.GetAction())
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.String("user_email", req.Identity.Email), attribute.String("instance_id", req.Id))

	err := req.Validate()
	if err != nil {
		span.AddEvent("validation failed")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, status.New(codes.InvalidArgument, err.Error()).Err()
	}
	engID, err := c.authenticate(ctx, req.GetIdentity())
	if err != nil {
		span.AddEvent("authentication failed")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, err
	}
	span.SetAttributes(attribute.Int("user_id", engID))

	instID, err := strconv.Atoi(req.GetId())
	if err != nil {
		span.AddEvent("bad instance id")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		logger.Debug("Bad instance id:", req.GetId())
		return nil, status.New(codes.InvalidArgument, "bad request").Err()
	}
	info, err := c.devEnvInstancesDB.Get(ctx, instID)
	if err != nil {
		span.AddEvent("fail to get instance")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		logger.Error("Fail to get information about instance", err)
		return nil, status.New(codes.Internal, "internal error").Err()
	}
	if info.OwnerID != engID {
		span.AddEvent("not authorized")
		span.SetStatus(otelCodes.Error, "fail")
		logger.Debugf("Engineer %d tried to %s instance id %d with owner %d", engID, req.GetAction(), info.ID, info.OwnerID)
		return nil, status.New(codes.PermissionDenied, fmt.Sprintf("unauthorized to %s this instance", req.GetAction())).Err()
	}

	awsCtx, awsSpan := otel.Tracer("fleet").Start(ctx, "aws.ec2.change_stage",
		trace.WithAttributes(attribute.String("ec2_desired_state", req.GetAction())))
	var out interface{}
	resState := state.InstanceStateFailed
	switch req.GetAction() {
	case "start":
		{
			out, err = c.intEC2Runner.StartInstances(awsCtx, &awsEC2SDK.StartInstancesInput{
				InstanceIds: []string{info.AwsID.String},
			})
			resState = state.InstanceStateRunning
		}
	case "stop":
		{
			out, err = c.intEC2Runner.StopInstances(awsCtx, &awsEC2SDK.StopInstancesInput{
				InstanceIds: []string{info.AwsID.String},
			})
			resState = state.InstanceStateStopped
		}
	case "terminate":
		{
			out, err = c.intEC2Runner.TerminateInstances(awsCtx, &awsEC2SDK.TerminateInstancesInput{
				InstanceIds: []string{info.AwsID.String},
			})
			resState = state.InstanceStateTerminated
		}
	}
	if err != nil {
		awsSpan.AddEvent("fail to change ec2 state")
		awsSpan.RecordError(err)
		awsSpan.SetStatus(otelCodes.Error, "fail")
		awsSpan.End()
		logger.Errorf("Fail to %s instance in aws: %v", req.GetAction(), err)
		c.failInstance(awsCtx, instID)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, status.New(codes.Internal, "internal error").Err()
	}

	var instCount int
	switch req.GetAction() {
	case "start":
		instCount = len(out.(*awsEC2SDK.StartInstancesOutput).StartingInstances)
	case "stop":
		instCount = len(out.(*awsEC2SDK.StopInstancesOutput).StoppingInstances)
	case "terminate":
		instCount = len(out.(*awsEC2SDK.TerminateInstancesOutput).TerminatingInstances)
	}
	if instCount != 1 {
		awsSpan.AddEvent("bad answer from aws")
		awsSpan.SetStatus(otelCodes.Error, "fail")
		awsSpan.End()
		logger.Errorf("Fail to %s instance, bad answer from aws. Number of %s instances: %d", req.GetAction(), resState, instCount)
		c.failInstance(awsCtx, instID)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, status.New(codes.Internal, "internal error").Err()
	}
	awsSpan.End()

	err = c.devEnvInstancesDB.UpdateState(ctx, []int{instID}, resState)
	if err != nil {
		span.AddEvent("fail to update instance state")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		logger.Errorf("Fail to update state of %s instance: %v", resState, err)
		return nil, status.New(codes.Internal, "internal error").Err()
	}
	span.SetStatus(otelCodes.Ok, "success")
	return new(controller.ChangeInstanceStateReply), nil
}

func (c *Controller) ListInstances(ctx context.Context, req *controller.ListRequest) (*controller.ListReply, error) {
	logger := log.EnrichWithTrace(ctx, c.logger).With("user_email", req.Identity.Email)
	logger.Debug("Got ListInstances request")
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(attribute.String("user_email", req.Identity.Email))

	err := req.Validate()
	if err != nil {
		span.AddEvent("validation failed")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, status.New(codes.InvalidArgument, err.Error()).Err()
	}

	id, err := c.authenticate(ctx, req.GetIdentity())
	if err != nil {
		span.AddEvent("authentication failed")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, err
	}
	span.SetAttributes(attribute.Int("user_id", id))

	list, err := c.devEnvInstancesDB.List(ctx, id)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		logger.Error("Fail to list instances", err)
		return nil, status.New(codes.Internal, "internal error").Err()
	}

	res := &controller.ListReply{
		Instances: make([]*controller.InstanceInfo, 0),
	}
	for _, v := range list {
		if req.GetAll() || (slices.Contains(state.InstanceRunningStates, v.State)) {
			res.Instances = append(res.Instances, &controller.InstanceInfo{
				Id:    strconv.Itoa(v.ID),
				Name:  v.Name,
				AwsID: v.AwsID.String,
				Ip:    v.PrivateIP.String,
				Owner: v.OwnerEmail,
				State: string(v.State),
			})
		}
	}
	span.SetStatus(otelCodes.Ok, "success")
	return res, nil
}

func (c *Controller) GetInstance(ctx context.Context, req *controller.GetInstanceRequest) (*controller.GetInstanceReply, error) {
	logger := log.EnrichWithTrace(ctx, c.logger).With("user_email", req.Identity.Email)
	logger.Debug("Got GetInstance request")
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(attribute.String("user_email", req.Identity.Email))

	err := req.Validate()
	if err != nil {
		span.AddEvent("validation failed")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, status.New(codes.InvalidArgument, err.Error()).Err()
	}

	id, err := c.authenticate(ctx, req.GetIdentity())
	if err != nil {
		span.AddEvent("authentication failed")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, err
	}
	span.SetAttributes(attribute.Int("user_id", id))

	instID, err := strconv.Atoi(req.GetId())
	if err != nil {
		span.AddEvent("id conversion failed")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, err
	}
	inst, err := c.devEnvInstancesDB.Get(ctx, instID)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		logger.Error("Fail to get instance", err)
		return nil, status.New(codes.Internal, "internal error").Err()
	}

	res := &controller.GetInstanceReply{
		Instance: &controller.InstanceInfo{
			Id:    strconv.Itoa(inst.ID),
			Name:  inst.Name,
			AwsID: inst.AwsID.String,
			Ip:    inst.PrivateIP.String,
			Owner: inst.OwnerEmail,
			State: string(inst.State),
		},
	}
	span.SetStatus(otelCodes.Ok, "success")
	return res, nil
}

func (c *Controller) NotifyReadiness(ctx context.Context, req *controller.ReadinessRequest) (*controller.ReadinessReply, error) {
	logger := log.EnrichWithTrace(ctx, c.logger).With("instance_id", req.InstanceId)
	logger.Debug("Got NotifyReadiness request")
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(attribute.String("instance_id", req.InstanceId))

	err := req.Validate()
	if err != nil {
		span.AddEvent("validation failed")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, status.New(codes.InvalidArgument, err.Error()).Err()
	}

	if req.GetNotifyToken() != c.devEnvConfig.Readiness.ReadinessToken {
		span.AddEvent("authentication failed")
		span.SetStatus(otelCodes.Error, "fail")
		return nil, status.New(codes.Unauthenticated, "incorrect access token").Err()
	}

	instID, err := strconv.Atoi(req.GetInstanceId())
	if err != nil {
		logger.Error("Bad instance id:", req.GetInstanceId())
		span.AddEvent("bad instance id")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, status.New(codes.InvalidArgument, "bad request").Err()
	}

	instInfo, err := c.devEnvInstancesDB.Get(ctx, instID)
	if err != nil {
		logger.Error("Fail to get instance info", instID, err)
		span.AddEvent("fail to get instance info")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, status.New(codes.Internal, "internal error").Err()
	}
	if instInfo.State != "provisioned" {
		logger.Debugf("Instance %v is in state '%s', but should be 'provisioned'", instID, instInfo.State)
		span.AddEvent("wrong state")
		span.SetStatus(otelCodes.Error, "fail")
		return nil, status.New(codes.FailedPrecondition, "unexpected state").Err()
	}

	var newState state.InstanceState
	// two separate log messages because of different log levels
	if req.GetExitCode() == 0 {
		newState = state.InstanceStateRunning
		logger.Debugf("Received userdata exit code %d, setting instance state to '%s'", req.GetExitCode(), newState)
	} else {
		// try once to stop instance, if it fails instance will still be picked up and processed by scheduler later
		_, err = c.intEC2Runner.StopInstances(ctx, &awsEC2SDK.StopInstancesInput{
			InstanceIds: []string{instInfo.AwsID.String},
		})
		if err != nil {
			logger.Error("fail to stop instance: ", err)
		}
		newState = state.InstanceStateFailed
		logger.Warnf("Received userdata exit code %d, setting instance state to '%s'", req.GetExitCode(), newState)
	}

	err = c.devEnvInstancesDB.UpdateState(ctx, []int{instID}, newState)
	if err != nil {
		logger.Errorf("Fail to set instance state to be '%s': %v", newState, err)
		span.AddEvent("fail to set instance state")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, status.New(codes.Internal, "internal error").Err()
	}

	span.SetStatus(otelCodes.Ok, "success")
	return new(controller.ReadinessReply), nil
}

func (c *Controller) ForwardPQWebhook(ctx context.Context, req *controller.ForwardPQWebhookRequest) (*controller.ForwardPQWebhookReply, error) {
	logger := log.EnrichWithTrace(ctx, c.logger)
	logger.Debug("Got ForwardPQWebhook request")
	span := trace.SpanFromContext(ctx)

	instances, err := c.devEnvInstancesDB.ListHumanByState(ctx, state.InstanceStateRunning)
	if err != nil {
		logger.Error("Fail to list running instances: ", err)
		span.AddEvent("fail to list running instances")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, status.New(codes.Internal, "internal error").Err()
	}

	wg := sync.WaitGroup{}

	for _, instance := range instances {
		if !instance.PrivateIP.Valid {
			// instance does not have a private ip, just continue
			continue
		}

		instIP := instance.PrivateIP.String
		wg.Add(1)

		go func(instIP string) {
			defer wg.Done()
			rCtx, rCancel := context.WithTimeout(ctx, 5*time.Second)
			defer rCancel()
			//goland:noinspection HttpUrlsUsage
			req, err := http.NewRequestWithContext(rCtx, http.MethodPost, fmt.Sprintf("http://%s:8057/webhooks", instIP), bytes.NewBuffer(req.GetBody()))
			if err != nil {
				logger.Errorf("Fail to forward pq webhook request to instance with ip %s: %v", instIP, err)
				return
			}

			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json")
			req.Header.Set("is-redirect", "true")

			res, err := http.DefaultClient.Do(req)
			if err != nil {
				logger.Errorf("Fail to forward pq webhook request to instance with ip %s: %v", instIP, err)
			}
			err = res.Body.Close()
			if err != nil {
				logger.Error("Fail to close response body")
			}
		}(instIP)
	}
	wg.Wait()

	return new(controller.ForwardPQWebhookReply), nil
}

func (c *Controller) authenticate(ctx context.Context, identity *controller.EngineerIdentity) (int, error) {
	id, err := c.engineersDB.Authenticate(ctx, identity.Email, identity.Secret)
	if err != nil {
		c.logger.Error("Fail to authenticate engineer:", err)
		return id, status.New(codes.Internal, "internal error").Err()
	}
	if id == -1 {
		return id, status.New(codes.Unauthenticated, "authentication failed").Err()
	}
	return id, nil
}

func (c *Controller) failInstance(ctx context.Context, instID int) {
	dbErr := c.devEnvInstancesDB.UpdateState(ctx, []int{instID}, state.InstanceStateFailed)
	if dbErr != nil {
		c.logger.Error("Fail to update instance state to failed: ", instID, dbErr)
	}
}
