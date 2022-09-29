package scheduler

import (
	"context"
	"errors"
	"fmt"
	awsEC2SDK "github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/smithy-go"
	"github.com/go-co-op/gocron"
	"github.com/jmoiron/sqlx"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelCodes "go.opentelemetry.io/otel/codes"
	"go.uber.org/zap"
	"infra-tools/fleet/state"
	"infra-tools/foundation/aws"
	"infra-tools/foundation/log"
	"sync"
	"time"
)

type Scheduler struct {
	ec2         aws.EC2Runner
	instancesDB *state.DevEnvInstances
	cron        *gocron.Scheduler
	logger      *zap.SugaredLogger
}

func NewScheduler(ec2 aws.EC2Runner, db *sqlx.DB, l *zap.SugaredLogger) *Scheduler {
	return &Scheduler{ec2, state.NewDevEnvInstances(l.With("submodule", "db_devenv_instances"), db), gocron.NewScheduler(time.UTC), l}
}

func (s *Scheduler) InitializeEC2Stop(stopTime []string) error {
	cron := s.cron.Every(1).Day().Tag("ec2_stop")
	for _, t := range stopTime {
		cron = cron.At(t)
	}

	_, err := cron.Do(func() { s.ec2Stop() })
	if err != nil {
		return err
	}
	cron.StartAsync()
	return nil
}

func (s *Scheduler) ec2Stop() {
	spanCtx, span := otel.Tracer("fleet").Start(context.Background(), "scheduler.ec2_stop")
	defer span.End()
	logger := log.EnrichWithTrace(spanCtx, s.logger).With("submodule", "ec2_stop")
	logger.Info("Scheduled instance stop started")

	ctx, cancel := context.WithTimeout(spanCtx, 30*time.Second)
	defer cancel()
	instData, err := s.instancesDB.ListHumanByState(ctx, []state.InstanceState{state.InstanceStateRunning})
	if err != nil {
		span.AddEvent("list instances failed")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		logger.Errorw(fmt.Sprintf("Can't continue stopping instances due to fail to list instances: %s", err.Error()), "error", err)
		return
	}
	// It is not clear how AWS API StopInstances method behaves if errors occur => we invoke StopInstances for each
	// instance separately
	successList := make([]int, 0, len(instData))
	failList := make([]int, 0)
	var wg sync.WaitGroup
	for _, d := range instData {
		wg.Add(1)
		go func(info state.InstanceInfo) {
			defer wg.Done()
			ctx, instSpan := otel.Tracer("fleet").Start(spanCtx, "scheduler.ec2_stop.instance")
			instSpan.SetAttributes(attribute.String("ec2_aws_id", info.AwsID.String))
			_, err := s.ec2.StopInstances(ctx, &awsEC2SDK.StopInstancesInput{
				InstanceIds: []string{info.AwsID.String},
			})
			if err != nil {
				instSpan.AddEvent("EC2 API stop instance failed")
				instSpan.RecordError(err)
				instSpan.SetStatus(otelCodes.Error, "fail")
				logger.Errorw(fmt.Sprintf("Fail from EC2 API Stop instance: %s", err.Error()), "error", err, "aws_id", info.AwsID)
				var genErr *smithy.GenericAPIError
				if errors.As(err, &genErr) && isEC2FailureErrCode(genErr.Code) {
					failList = append(failList, info.ID)
					return
				}
				// Unexpected error. Probably transient error. We should do nothing. We will try to stop the instance again later.
				// If unexpected error repeat all the time for a particular instance, we can detect it based on updated_date column
				instSpan.SetAttributes(attribute.Bool("unexpected_error", true))
				return
			}
			instSpan.SetStatus(otelCodes.Ok, "success")
			successList = append(successList, info.ID)
		}(d)
	}
	wg.Wait()
	if len(successList) > 0 {
		err = s.instancesDB.UpdateState(ctx, successList, state.InstanceStateStopped)
		if err != nil {
			span.AddEvent("fail to update state to 'stopped'")
			span.RecordError(err)
			logger.Errorw(fmt.Sprintf("Fail to update state to 'stopped': %s", err.Error()), "error", err, "ids", successList)
		}
	}
	if len(failList) > 0 {
		err = s.instancesDB.UpdateState(ctx, failList, state.InstanceStateFailed)
		if err != nil {
			span.AddEvent("fail to update state to 'failed'")
			span.RecordError(err)
			logger.Errorw(fmt.Sprintf("Fail to update state to 'failed': %s", err.Error()), "error", err, "ids", failList)
		}
	}
	span.SetStatus(otelCodes.Ok, "success")
	logger.Info("Scheduled instance stop finished")
}

func isEC2FailureErrCode(code string) bool {
	return code == "InvalidInstanceID.NotFound" || code == "InvalidInstanceID.Malformed" || code == "IncorrectInstanceState"
}
