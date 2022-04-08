package rpc

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	awsEC2SDK "github.com/aws/aws-sdk-go-v2/service/ec2"
	awsEC2SDKTypes "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/credentials/stscreds"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/ecr"
	"github.com/aws/aws-sdk-go/service/ssm"
	git "github.com/go-git/go-git/v5"
	gitConfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/storage/memory"
	"github.com/jmoiron/sqlx"
	_ "github.com/mwitkow/go-proto-validators" // required to compile proto
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelCodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"infra-tools/fleet/config"
	"infra-tools/fleet/rpc/controller"
	"infra-tools/fleet/rpc/errdetails"
	"infra-tools/fleet/state"
	"infra-tools/foundation/log"
	"os"
	"strconv"
	"strings"
	"text/template"
	"time"
)

// Controller server is used to implement helloworld.GreeterServer.
type Controller struct {
	controller.UnimplementedControllerServer
	instancesDB        *state.Instances
	engineersDB        *state.Engineers
	logger             *zap.SugaredLogger
	shutdown           chan os.Signal
	awsEC2             EC2Runner
	ec2Conf            config.EC2Config
	engConf            config.EngineerConfig
	githubToken        string
	allMicroservices   []config.Microservice
	allChaincodes      []config.Chaincode
	readinessCallbacks map[int]chan struct{}
}

type EC2Runner interface {
	RunInstances(context.Context, *awsEC2SDK.RunInstancesInput, ...func(*awsEC2SDK.Options)) (*awsEC2SDK.RunInstancesOutput, error)
	TerminateInstances(context.Context, *awsEC2SDK.TerminateInstancesInput, ...func(*awsEC2SDK.Options)) (*awsEC2SDK.TerminateInstancesOutput, error)
	StopInstances(context.Context, *awsEC2SDK.StopInstancesInput, ...func(*awsEC2SDK.Options)) (*awsEC2SDK.StopInstancesOutput, error)
	StartInstances(context.Context, *awsEC2SDK.StartInstancesInput, ...func(*awsEC2SDK.Options)) (*awsEC2SDK.StartInstancesOutput, error)
}

type MsTag struct {
	Name string
	Tag  string
}

type CcVersion struct {
	Name string
	Tag  string
	Type string // either "branch" or "tag"
}

type TemplateData struct {
	SSHKey            string
	Mode              string
	InstanceID        string
	NotifyToken       string
	MicroserviceTags  []*MsTag
	ChaincodeVersions []*CcVersion
}

func NewController(db *sqlx.DB, l *zap.SugaredLogger, sd chan os.Signal, sdk EC2Runner, ec2c config.EC2Config,
	engConf config.EngineerConfig, githubToken string, microservices []config.Microservice, chaincodes []config.Chaincode) *Controller {
	return &Controller{
		instancesDB:        state.NewInstances(l.With("submodule", "db_engineers"), db),
		engineersDB:        state.NewEngineers(l.With("submodule", "db_instances"), db),
		shutdown:           sd,
		logger:             l,
		awsEC2:             sdk,
		ec2Conf:            ec2c,
		engConf:            engConf,
		githubToken:        githubToken,
		allMicroservices:   microservices,
		allChaincodes:      chaincodes,
		readinessCallbacks: make(map[int]chan struct{}),
	}
}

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

	count, err := c.instancesDB.CountRunning(ctx, engID)
	if err != nil {
		span.AddEvent("fail to count instances")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		logger.Error("Fail to count instances in database", err)
		return nil, status.New(codes.Internal, "internal error").Err()
	}
	if count >= c.engConf.InstanceLimit {
		s := status.New(codes.ResourceExhausted, "exceeded limit of running instances")
		sd, err := s.WithDetails(&errdetails.QuotaFailure{Violations: []*errdetails.QuotaFailure_Violation{
			{Subject: "instance_number", Description: "limit is " + strconv.Itoa(c.engConf.InstanceLimit)},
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
	instID, err := c.instancesDB.Init(ctx, instName, engID)
	if err != nil {
		span.AddEvent("fail to init instance")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		logger.Error("Fail to init instance in database", err)
		return nil, status.New(codes.Internal, "internal error").Err()
	}

	var num int32 = 1
	tags := c.ec2Conf.Tags
	tags["Name"] = "fleet-dev-" + instName
	tags["fleet.owner"] = req.GetIdentity().Email
	tags["group"] = "dev"
	var awsTags []awsEC2SDKTypes.Tag
	for k, v := range c.ec2Conf.Tags {
		key := k
		value := v
		awsTags = append(awsTags, awsEC2SDKTypes.Tag{Key: &key, Value: &value})
	}
	microservicesConfig := req.GetMicroservices()
	msTags, ccVersions, err := c.getVersionConfig(ctx, microservicesConfig)
	if err != nil {
		span.AddEvent("fail to get version config")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		span.End()
		logger.Error("Fail to get ms versions config", err)
		return nil, err
	}

	ec2Ctx, ec2Span := otel.Tracer("fleet").Start(ctx, "aws.ec2.runInstance")
	templateData := TemplateData{
		SSHKey:            req.GetIdentity().GetPublickey(),
		Mode:              microservicesConfig.GetMode(),
		MicroserviceTags:  msTags,
		ChaincodeVersions: ccVersions,
	}
	t, err := template.New("UserData").Parse(c.ec2Conf.UserData)
	if err != nil {
		ec2Span.AddEvent("fail to parse UserData")
		ec2Span.RecordError(err)
		ec2Span.SetStatus(otelCodes.Error, "fail")
		ec2Span.End()
		logger.Error("Fail to parse UserData:", err)
		return nil, status.New(codes.Internal, "internal error").Err()
	}
	var rendered bytes.Buffer
	err = t.Execute(&rendered, templateData)
	if err != nil {
		ec2Span.AddEvent("fail to render UserData")
		ec2Span.RecordError(err)
		ec2Span.SetStatus(otelCodes.Error, "fail")
		ec2Span.End()
		logger.Error("Fail to render UserData:", err)
		return nil, status.New(codes.Internal, "internal error").Err()
	}
	userData := base64.StdEncoding.EncodeToString(rendered.Bytes())

	instanceType := req.GetType()
	if len(instanceType) == 0 {
		instanceType = c.ec2Conf.Type
	}

	out, err := c.awsEC2.RunInstances(ec2Ctx, &awsEC2SDK.RunInstancesInput{
		MaxCount: &num,
		MinCount: &num,
		IamInstanceProfile: &awsEC2SDKTypes.IamInstanceProfileSpecification{
			Arn: &c.ec2Conf.IAM,
		},
		ImageId:          &c.ec2Conf.AMI,
		InstanceType:     awsEC2SDKTypes.InstanceType(instanceType),
		KeyName:          &c.ec2Conf.KeyName,
		SecurityGroupIds: c.ec2Conf.SG,
		SubnetId:         &c.ec2Conf.Subnets[0],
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
		ec2Span.RecordError(err)
		ec2Span.SetStatus(otelCodes.Error, "fail")
		logger.Errorf("Unxecpected answer for RunInstances: got response with %d instances", len(out.Instances))
		c.failInstance(ec2Ctx, instID)
		ec2Span.End()
		st := status.New(codes.Internal, "internal error")
		return nil, st.Err()
	}
	ec2Span.End()

	privIP := *out.Instances[0].PrivateIpAddress
	awsID := *out.Instances[0].InstanceId
	err = c.instancesDB.AddDetails(ctx, instID, awsID, privIP)
	if err != nil {
		logger.Error("Fail to add details for launched instance")
		c.failInstance(ctx, instID)
		span.AddEvent("fail to add details for instance")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, status.New(codes.Internal, "internal error").Err()
	}

	readinessDone := make(chan struct{})
	go c.handleReadiness(instID, readinessDone, c.ec2Conf.ReadinessTimeout)
	c.readinessCallbacks[instID] = readinessDone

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
	info, err := c.instancesDB.Get(ctx, instID)
	if err != nil {
		span.AddEvent("fail to get instance")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		logger.Error("Fail to get information about instance", err)
		return nil, status.New(codes.Internal, "internal error").Err()
	}
	if info.OwnerID != engID {
		span.AddEvent("not authorized")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		logger.Debugf("Engineer %d tried to %s instance id %s with owner %d", engID, req.GetAction(), info.ID, info.OwnerID)
		return nil, status.New(codes.PermissionDenied, fmt.Sprintf("unauthorized to %s this instance", req.GetAction())).Err()
	}

	awsCtx, awsSpan := otel.Tracer("fleet").Start(ctx, "aws.ec2.change_stage",
		trace.WithAttributes(attribute.String("ec2_desired_state", req.Action)))
	var out interface{}
	resState := "failed"
	switch req.GetAction() {
	case "start":
		{
			out, err = c.awsEC2.StartInstances(awsCtx, &awsEC2SDK.StartInstancesInput{
				InstanceIds: []string{info.AwsID.String},
			})
			resState = "running"
		}
	case "stop":
		{
			out, err = c.awsEC2.StopInstances(awsCtx, &awsEC2SDK.StopInstancesInput{
				InstanceIds: []string{info.AwsID.String},
			})
			resState = "stopped"
		}
	case "terminate":
		{
			out, err = c.awsEC2.TerminateInstances(awsCtx, &awsEC2SDK.TerminateInstancesInput{
				InstanceIds: []string{info.AwsID.String},
			})
			resState = "terminated"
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
		awsSpan.RecordError(err)
		awsSpan.SetStatus(otelCodes.Error, "fail")
		awsSpan.End()
		logger.Errorf("Fail to %s instance, bad answer from aws. Number of %s instances: %d", req.GetAction(), resState, instCount)
		c.failInstance(awsCtx, instID)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, status.New(codes.Internal, "internal error").Err()
	}
	awsSpan.End()

	err = c.instancesDB.UpdateState(ctx, instID, resState)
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

	list, err := c.instancesDB.List(ctx, id)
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
		if req.GetAll() || (containsString(state.InstanceRunningStates, v.State)) {
			res.Instances = append(res.Instances, &controller.InstanceInfo{
				Id:    v.ID,
				Name:  v.Name,
				AwsID: v.AwsID.String,
				Ip:    v.PrivateIP.String,
				Owner: v.OwnerEmail,
				State: v.State,
			})
		}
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

	if req.GetNotifyToken() != c.ec2Conf.ReadinessToken {
		span.AddEvent("authentication failed")
		span.RecordError(err)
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

	if readinessDone, ok := c.readinessCallbacks[instID]; ok {
		close(readinessDone)
	} else {
		logger.Error("Readiness callback was not found for instance ID", instID)
	}

	instInfo, err := c.instancesDB.Get(ctx, instID)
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
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, status.New(codes.FailedPrecondition, "unexpected state").Err()
	}

	err = c.instancesDB.UpdateState(ctx, instID, "running")
	if err != nil {
		logger.Errorf("Fail to set instance state to be 'running': %v", err)
		span.AddEvent("fail to set instance state")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, status.New(codes.Internal, "internal error").Err()
	}

	span.SetStatus(otelCodes.Ok, "success")
	return new(controller.ReadinessReply), nil
}

func (c *Controller) GracefulShutdown(ctx context.Context) error {
	// TODO
	return nil
}

func (c *Controller) handleReadiness(instID int, done chan struct{}, timeout int) {
	t := time.NewTimer(time.Duration(timeout) * time.Millisecond)
	select {
	case <-done:
		t.Stop()
		break
	case <-t.C:
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := c.instancesDB.UpdateState(ctx, instID, "failed")
		if err != nil {
			c.logger.Errorf("Fail to set instance state to be 'failed': %v", err)
		}
		break
	}
	delete(c.readinessCallbacks, instID)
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
	dbErr := c.instancesDB.UpdateState(ctx, instID, "failed")
	if dbErr != nil {
		c.logger.Error("Fail to update instance state to failed: ", instID, dbErr)
	}
}

// fillMsPreset function fills a microservices preset with the same tag for all microservices
func (c *Controller) fillMsPreset(tag string) []*MsTag {
	var s []*MsTag
	for _, ms := range c.allMicroservices {
		s = append(s, &MsTag{
			Name: ms.Name,
			Tag:  tag,
		})
	}
	return s
}

// fillCcPreset function fills a chaincodes preset with the same tag and type for all chaincodes
func (c *Controller) fillCcPreset(tag string, _type string) []*CcVersion {
	var s []*CcVersion
	for _, cc := range c.allChaincodes {
		s = append(s, &CcVersion{
			Name: cc.Name,
			Tag:  tag,
			Type: _type,
		})
	}
	return s
}

// getLatestVersionedMs function gets latest semantically tagged version of each microservice
func (c *Controller) getLatestVersionedMs(ctx context.Context) ([]*MsTag, error) {
	sess, err := session.NewSession(&aws.Config{
		Region: aws.String("eu-central-1"),
	})
	if err != nil {
		return nil, err
	}
	svc := ecr.New(sess)
	var s []*MsTag
	for _, ms := range c.allMicroservices {
		latest, err := getLatestEcrRepoTag(ctx, svc, ms.Repo)
		if err != nil {
			return nil, err
		}
		s = append(s, &MsTag{
			Name: ms.Name,
			Tag:  latest,
		})
	}
	return s, nil
}

// getLatestVersionedCc function gets latest semantically tagged version of each chaincode
func (c *Controller) getLatestVersionedCc(ctx context.Context) ([]*CcVersion, error) {
	var s []*CcVersion
	for _, cc := range c.allChaincodes {
		latest, err := getLatestGitRepoTag(ctx, c.githubToken, cc.Repo)
		if err != nil {
			return nil, err
		}
		s = append(s, &CcVersion{
			Name: cc.Name,
			Tag:  latest,
			Type: "tag",
		})
	}
	return s, nil
}

// getMsVersions function assumes a role in prod account and then gets -msVersions parameter from paramterer store
func (c *Controller) getMsVersions(ctx context.Context, clusterName string) ([]*MsTag, []*CcVersion, error) {
	var ms []*MsTag
	var ccs []*CcVersion

	sess, err := session.NewSession()
	if err != nil {
		return nil, nil, err
	}

	roleToAssumeArn := "arn:aws:iam::859852753396:role/int-fleet-server"

	sess, err = session.NewSession(&aws.Config{
		Region: aws.String("eu-central-1"),
		Credentials: stscreds.NewCredentials(
			sess,
			roleToAssumeArn,
			func(provider *stscreds.AssumeRoleProvider) {
				provider.RoleSessionName = "fleet_get_ms_versions"
			},
		),
	})
	if err != nil {
		return nil, nil, err
	}

	svc := ssm.New(sess)
	parameterName := fmt.Sprintf("%s-msVersions", clusterName)

	res, err := svc.GetParameterWithContext(ctx, &ssm.GetParameterInput{
		Name: &parameterName,
	})
	if err != nil {
		return nil, nil, err
	}

	var msVersions map[string]string
	err = json.Unmarshal([]byte(*res.Parameter.Value), &msVersions)
	if err != nil {
		return nil, nil, err
	}

	for _, cc := range c.allChaincodes {
		if val, ok := msVersions[cc.MsVersionsKey]; ok {
			ccs = append(ccs, &CcVersion{
				Name: cc.Name,
				Tag:  val,
				Type: "tag",
			})
		}
	}

	if val, ok := msVersions["dvs1"]; ok {
		msVersions["dvs"] = val // special case for dvs
	}

	ms = mapToSliceOfMsTag(msVersions)
	return ms, ccs, nil
}

// getPreset function gets preset values based on the name of preset (rc, qa/latest, versioned, cluster name)
func (c *Controller) getPreset(ctx context.Context, name string) ([]*MsTag, []*CcVersion, error) {
	var ms []*MsTag
	var cc []*CcVersion
	var err error
	switch name {
	case "rc":
		{
			ms = c.fillMsPreset("rc")
			cc = c.fillCcPreset("release-candidate", "branch")
		}
	case "", "qa", "latest":
		{
			ms = c.fillMsPreset("latest")
			cc = c.fillCcPreset("master", "branch")
		}
	case "versioned":
		{
			ms, err = c.getLatestVersionedMs(ctx)
			if err != nil {
				return nil, nil, err
			}
			cc, err = c.getLatestVersionedCc(ctx)
			if err != nil {
				return nil, nil, err
			}
		}
	default:
		{
			ms, cc, err = c.getMsVersions(ctx, name)
			if err != nil {
				return nil, nil, err
			}
		}
	}
	return ms, cc, err
}

// getVersionConfig function returns slice of MsTag's and slice of CcVersion's ready to use in template
// by using variables in microservices config received from client (preset and specific versions)
func (c *Controller) getVersionConfig(ctx context.Context, microservicesConfig *controller.MicroservicesConfig) ([]*MsTag, []*CcVersion, error) {
	spanCtx, span := otel.Tracer("fleet").Start(ctx, "env.buildVersionConfig")
	defer span.End()

	microservicesTags := microservicesConfig.GetMicroserviceTags()
	chaincodesVersions := microservicesConfig.GetChaincodeVersions()

	preset := microservicesConfig.GetPreset()
	msPreset, ccPreset, err := c.getPreset(spanCtx, preset)
	if err != nil {
		span.AddEvent("fail to get preset")
		span.RecordError(err)
		return nil, nil, status.New(codes.InvalidArgument, fmt.Sprintf("Failed to get preset: %v", err)).Err()
	}

	for _, ms := range msPreset {
		if val, ok := microservicesTags[strings.ToLower(ms.Name)]; ok { // ToLower needed because viper lowercases all names on client side
			ms.Tag = val
		}
	}

	for _, cc := range ccPreset {
		if val, ok := chaincodesVersions[strings.ToLower(cc.Name)]; ok { // ToLower needed because viper lowercases all names on client side
			cc.Tag = val.GetTag()
			cc.Type = val.GetType()
		}
	}

	return msPreset, ccPreset, nil
}

// mapToSliceOfMsTag function creates a slice of MsTag instances from a map of names to versions (needed for templating)
func mapToSliceOfMsTag(m map[string]string) []*MsTag {
	var s []*MsTag
	for key, value := range m {
		s = append(s, &MsTag{
			Name: key,
			Tag:  value,
		})
	}
	return s
}

// recursiveTagLess function compares each part of a semantic tag
func recursiveTagLess(partsOne, partsTwo []string) bool {
	if len(partsOne) == 0 {
		return true
	}
	if len(partsTwo) == 0 {
		return false
	}
	partOne, err := strconv.Atoi(partsOne[0])
	if err != nil {
		return true
	}
	partTwo, err := strconv.Atoi(partsTwo[0])
	if err != nil {
		return false
	}

	if partOne < partTwo {
		return true
	} else if partOne > partTwo {
		return false
	}

	return recursiveTagLess(partsOne[1:], partsTwo[1:])
}

// tagLess function compares two semantic tags (e.g. v1.2.3) and returns if the first one is smaller than second
func tagLess(tagOne, tagTwo string) bool {
	toParts := func(tag string) []string {
		return strings.Split(strings.TrimPrefix(tag, "v"), ".")
	}

	return recursiveTagLess(toParts(tagOne), toParts(tagTwo))
}

// getLatestEcrRepoTag gets latest semantically versioned tag from ECR repo
func getLatestEcrRepoTag(ctx context.Context, svc *ecr.ECR, name string) (string, error) {
	latest := "latest"
	latestPushedAt := time.Unix(0, 0)

	tagStatus := "TAGGED"
	registry := "859852753396"

	err := svc.DescribeImagesPagesWithContext(ctx, &ecr.DescribeImagesInput{
		Filter:         &ecr.DescribeImagesFilter{TagStatus: &tagStatus},
		RepositoryName: &name,
		RegistryId:     &registry,
	}, func(res *ecr.DescribeImagesOutput, _ bool) bool {
		for _, image := range res.ImageDetails {
			for _, tag := range image.ImageTags {
				if strings.HasPrefix(*tag, "v") {
					if image.ImagePushedAt.After(latestPushedAt) {
						latest = *tag
						latestPushedAt = *image.ImagePushedAt
					}
				}
			}
		}
		return true
	})
	if err != nil {
		return "", err
	}
	return latest, nil
}

// getLatestGitRepoTag gets latest semantically versioned tag from remote GitHub repo
func getLatestGitRepoTag(ctx context.Context, token, name string) (string, error) {
	latest := "HEAD"

	remote := git.NewRemote(memory.NewStorage(), &gitConfig.RemoteConfig{
		Name: "origin",
		URLs: []string{
			fmt.Sprintf("https://Optherium:%s@github.com/Optherium/%s", token, name),
		},
	})
	list, err := remote.ListContext(ctx, &git.ListOptions{})
	if err != nil {
		return "", err
	}
	for _, ref := range list {
		if ref.Name().IsTag() && strings.HasPrefix(ref.Name().Short(), "v") {
			if tagLess(latest, ref.Name().Short()) {
				latest = ref.Name().Short()
			}
		}
	}
	return latest, nil
}

// containsString function tests if slice of strings contains an element
func containsString(s []string, e string) bool {
	for _, i := range s {
		if e == i {
			return true
		}
	}
	return false
}
