package rpc

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	awsEC2SDK "github.com/aws/aws-sdk-go-v2/service/ec2"
	awsEC2SDKTypes "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelCodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/exp/slices"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"infra-tools/fleet/env"
	"infra-tools/foundation/aws"
	"infra-tools/foundation/log"
	"infra-tools/proto/fleet/rpc/controller"
	"net/http"
	"strings"
	"time"
)

const (
	IntAccountID  = "247521507133"
	ProdAccountID = "859852753396"
)

func (c *Controller) HandleGithubJobUpdate(ctx context.Context, req *controller.HandleGithubJobUpdateRequest) (*controller.HandleGithubJobUpdateReply, error) {
	logger := log.EnrichWithTrace(ctx, c.logger).With("workflow_job_id", req.GetWorkflowJob().GetId(), "action", req.GetAction())
	logger.Debug("Got HandleGithubJobUpdate request")
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(attribute.Int("workflow_job_id", int(req.GetWorkflowJob().GetId())))

	// if the requested runner is not self-hosted or not a fleet runner return OK
	if !slices.Contains(req.GetWorkflowJob().GetLabels(), "self-hosted") ||
		!slices.Contains(req.GetWorkflowJob().GetLabels(), "fleet") {
		return &controller.HandleGithubJobUpdateReply{}, nil
	}

	jobID := int(req.GetWorkflowJob().GetId())

	switch req.GetAction() {
	case "queued":
		{
			iamProfile, err := getIAMForLabels(c.githubRunnersConf.IAM, req.GetWorkflowJob().GetLabels())
			if err != nil {
				span.AddEvent("fail to find iam profile for requested labels")
				span.RecordError(err)
				span.SetStatus(otelCodes.Error, "fail")
				logger.Error("Fail to find iam profile for requested labels: ", err)
				return nil, status.New(codes.Internal, "internal error").Err()
			}

			arnParts := strings.Split(iamProfile, ":")
			if len(arnParts) != 6 {
				span.AddEvent("got invalid arn for instance profile")
				span.SetStatus(otelCodes.Error, "fail")
				logger.Error("got invalid arn for instance profile")
				return nil, status.New(codes.Internal, "internal error").Err()
			}

			accountID := arnParts[4]
			var ec2Runner aws.EC2Runner
			switch accountID {
			case IntAccountID:
				ec2Runner = c.intEC2Runner
			case ProdAccountID:
				ec2Runner = c.prodEC2Runner
			default:
				span.AddEvent("instance profile is in unknown account")
				span.SetStatus(otelCodes.Error, "fail")
				logger.Error("instance profile is in unknown account: ", accountID)
				return nil, status.New(codes.Internal, "internal error").Err()
			}

			ec2Config, ok := c.githubRunnersConf.EC2[accountID]
			if !ok {
				span.AddEvent("missing ec2Config for account")
				span.SetStatus(otelCodes.Error, "fail")
				logger.Error("missing ec2Config for account: ", accountID)
				return nil, status.New(codes.Internal, "internal error").Err()
			}

			tags := ec2Config.Tags
			tags["Name"] = fmt.Sprintf("sl-githubRunner-fleet-%d", jobID)
			var awsTags []awsEC2SDKTypes.Tag
			for k, v := range tags {
				key := k
				value := v
				awsTags = append(awsTags, awsEC2SDKTypes.Tag{Key: &key, Value: &value})
			}

			runnerRegistrationToken, err := c.getRunnerRegistrationToken(ctx)
			if err != nil {
				span.AddEvent("fail to get runner registration token")
				span.RecordError(err)
				span.SetStatus(otelCodes.Error, "fail")
				logger.Error("Fail to get runner registration token: ", err)
				return nil, status.New(codes.Internal, "internal error").Err()
			}

			templateData := map[string]interface{}{
				"labels":                    req.GetWorkflowJob().GetLabels(),
				"job_id":                    jobID,
				"runner_registration_token": runnerRegistrationToken,
			}
			userDataString, err := env.RenderTemplate(ec2Config.UserData, templateData)
			if err != nil {
				span.AddEvent("fail to render user data")
				span.RecordError(err)
				span.SetStatus(otelCodes.Error, "fail")
				logger.Error("Fail to render user data for github runner: ", err)
				return nil, status.New(codes.Internal, "internal error").Err()
			}
			userData := base64.StdEncoding.EncodeToString([]byte(userDataString))

			count := int32(1)
			metadataHopLimit := int32(2)

			ec2Ctx, ec2Span := otel.Tracer("fleet").Start(ctx, "aws.ec2.runInstance")
			runInstancesInput := &awsEC2SDK.RunInstancesInput{
				MaxCount: &count,
				MinCount: &count,
				IamInstanceProfile: &awsEC2SDKTypes.IamInstanceProfileSpecification{
					Arn: &iamProfile,
				},
				ImageId:      &ec2Config.AMI,
				InstanceType: awsEC2SDKTypes.InstanceType(ec2Config.Type),
				// terminate on shutdown because instance is ephemeral
				InstanceInitiatedShutdownBehavior: awsEC2SDKTypes.ShutdownBehaviorTerminate,
				InstanceMarketOptions: &awsEC2SDKTypes.InstanceMarketOptionsRequest{
					MarketType: "spot",
					SpotOptions: &awsEC2SDKTypes.SpotMarketOptions{
						SpotInstanceType: "one-time",
					},
				},
				KeyName: &ec2Config.KeyName,
				MetadataOptions: &awsEC2SDKTypes.InstanceMetadataOptionsRequest{
					HttpEndpoint:            awsEC2SDKTypes.InstanceMetadataEndpointStateEnabled,
					HttpPutResponseHopLimit: &metadataHopLimit,
				},
				SecurityGroupIds: ec2Config.SG,
				SubnetId:         &ec2Config.Subnets[0],
				TagSpecifications: []awsEC2SDKTypes.TagSpecification{
					{
						ResourceType: awsEC2SDKTypes.ResourceTypeInstance,
						Tags:         awsTags,
					},
				},
				UserData: &userData,
			}
			out, err := ec2Runner.RunInstances(ec2Ctx, runInstancesInput)
			if err != nil {
				// retry with a non-spot instance
				runInstancesInput.InstanceMarketOptions = nil
				out, err = ec2Runner.RunInstances(ec2Ctx, runInstancesInput)

				if err != nil {
					ec2Span.AddEvent("fail to run instance")
					ec2Span.RecordError(err)
					ec2Span.SetStatus(otelCodes.Error, "fail")
					logger.Error("Fail to RunInstances in AWS: ", err)
					ec2Span.End()
					return nil, status.New(codes.Internal, "internal error").Err()
				}
			}
			if len(out.Instances) != 1 {
				ec2Span.AddEvent("unexpected answer for RunInstance")
				ec2Span.SetStatus(otelCodes.Error, "fail")
				logger.Errorf("Unexpected answer for RunInstances: got response with %d instances", len(out.Instances))
				ec2Span.End()
				return nil, status.New(codes.Internal, "internal error").Err()
			}
			ec2Span.SetStatus(otelCodes.Ok, "success")
			ec2Span.End()
			awsID := *out.Instances[0].InstanceId
			err = c.githubRunnersDB.Add(ctx, awsID, jobID, accountID)
			if err != nil {
				span.AddEvent("fail to add github runner to DB")
				span.RecordError(err)
				span.SetStatus(otelCodes.Error, "fail")
				logger.Error("Fail to add github runner to DB: ", err)
				return nil, status.New(codes.Internal, "internal error").Err()
			}
		}
	case "completed":
		{
			runner, err := c.githubRunnersDB.Get(ctx, jobID)
			if err != nil {
				span.AddEvent("fail to get github runner from DB")
				span.RecordError(err)
				span.SetStatus(otelCodes.Error, "fail")
				logger.Errorf("Fail to get github runner by job id %d from DB: %v", jobID, err)
				return nil, status.New(codes.Internal, "internal error").Err()
			}
			var ec2Runner aws.EC2Runner
			switch runner.AccountID {
			case IntAccountID:
				ec2Runner = c.intEC2Runner
			case ProdAccountID:
				ec2Runner = c.prodEC2Runner
			default:
				span.AddEvent("runner instance is in unknown account")
				span.SetStatus(otelCodes.Error, "fail")
				logger.Error("runner instance is in unknown account: ", runner.AccountID)
				return nil, status.New(codes.Internal, "internal error").Err()
			}
			ec2Ctx, ec2Span := otel.Tracer("fleet").Start(ctx, "aws.ec2.terminateInstances")
			out, err := ec2Runner.TerminateInstances(ec2Ctx, &awsEC2SDK.TerminateInstancesInput{
				InstanceIds: []string{runner.AwsID},
			})
			if err != nil {
				ec2Span.AddEvent("fail to terminate github runner")
				ec2Span.RecordError(err)
				ec2Span.SetStatus(otelCodes.Error, "fail")
				logger.Error("Fail to terminate github runner: ", err)
				ec2Span.End()
				return nil, status.New(codes.Internal, "internal error").Err()
			}
			if len(out.TerminatingInstances) != 1 {
				ec2Span.AddEvent("fail to terminate github runner: bad answer from aws")
				ec2Span.SetStatus(otelCodes.Error, "fail")
				logger.Errorf("Fail to terminate github runner: bad answer from aws: %d instances terminating instead of 1", len(out.TerminatingInstances))
				ec2Span.End()
				return nil, status.New(codes.Internal, "internal error").Err()
			}
			ec2Span.SetStatus(otelCodes.Ok, "success")
			ec2Span.End()
		}
	case "in_progress":
		//nolint:revive // we know it exists but don't really care
		{
		}
	default:
		{
			span.AddEvent("unknown action in workflow job update request")
			span.SetStatus(otelCodes.Error, "fail")
			logger.Error("Unknown action in github workflow job update request")
			return nil, status.New(codes.Internal, "internal error").Err()
		}
	}

	return &controller.HandleGithubJobUpdateReply{}, nil
}

func (c *Controller) getRunnerRegistrationToken(ctx context.Context) (string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost,
		"https://api.github.com/orgs/Optherium/actions/runners/registration-token", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", fmt.Sprintf("token %s", c.githubRunnersConf.Github.Token))
	client := http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() {
		e := resp.Body.Close()
		if e != nil {
			c.logger.Error("fail to close body: ", e)
		}
	}()
	var response map[string]interface{}
	err = json.NewDecoder(resp.Body).Decode(&response)
	if err != nil {
		return "", err
	}
	var token string
	if tokenI, ok := response["token"]; !ok {
		return "", errors.New("token field missing")
	} else if token, ok = tokenI.(string); !ok {
		return "", errors.New("token field is not a string")
	}
	return token, nil
}

func getIAMForLabels(instanceProfiles map[string]string, labels []string) (string, error) {
	for k, v := range instanceProfiles {
		if slices.Contains(labels, k) {
			return v, nil
		}
	}
	return "", fmt.Errorf("cannot find IAM Instance Profile for labels %v", labels)
}
