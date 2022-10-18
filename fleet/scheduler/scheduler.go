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

const MaxDaysInIdleState int = 2

type Scheduler struct {
	ec2         aws.EC2Runner
	instancesDB *state.DevEnvInstances
	cron        *gocron.Scheduler
	logger      *zap.SugaredLogger
}

func NewScheduler(ec2 aws.EC2Runner, db *sqlx.DB, l *zap.SugaredLogger) *Scheduler {
	return &Scheduler{
		ec2,
		state.NewDevEnvInstances(l.With("submodule", "db_devenv_instances"), db),
		gocron.NewScheduler(time.UTC),
		l,
	}
}

func (s *Scheduler) StartAsync() {
	s.cron.StartAsync()
}

func (s *Scheduler) InitializeEC2Stop(stopTime []string) error {
	cron := s.cron.Every(1).Day().Tag("ec2_stop_running")
	for _, t := range stopTime {
		cron = cron.At(t)
	}
	_, err := cron.Do(func() { s.ec2StopRunning() })
	if err != nil {
		return err
	}
	return nil
}

func (s *Scheduler) InitializeIdleEC2Handler(readinessTimeout int) error {
	cron := s.cron.Every(3).Hours().Tag("ec2_handle_idle")
	_, err := cron.Do(func() { s.handleIdleEC2(readinessTimeout) })
	if err != nil {
		return err
	}
	return nil
}

func (s *Scheduler) ec2StopRunning() {
	spanCtx, span := otel.Tracer("fleet").Start(context.Background(), "scheduler.ec2_stop_running")
	defer span.End()
	logger := log.EnrichWithTrace(spanCtx, s.logger).With("submodule", "ec2_stop_running")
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
			ctx, instSpan := otel.Tracer("fleet").Start(spanCtx, "scheduler.ec2_stop_running.instance")
			defer instSpan.End()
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
				if errors.As(err, &genErr) && isEC2ApiKnownFailureErrCode(genErr.Code) {
					failList = append(failList, info.ID)
					return
				}
				// Unexpected error. Probably transient error. We should do nothing. We will try to stop the instance again later.
				// If unexpected error occurs all the time for a particular instance, we can detect it based on updated_date column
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
			span.SetStatus(otelCodes.Error, "fail")
			return
		}
	}
	span.SetStatus(otelCodes.Ok, "success")
	logger.Info("Scheduled instance stop finished")
}

func (s *Scheduler) handleIdleEC2(readinessTimeout int) {
	spanCtx, span := otel.Tracer("fleet").Start(context.Background(), "scheduler.ec2_handle_idle")
	defer span.End()
	logger := log.EnrichWithTrace(spanCtx, s.logger).With("submodule", "ec2_handle_idle")
	logger.Info("Scheduled handler for idle ec2 has been started")

	ctx, cancel := context.WithTimeout(spanCtx, 30*time.Second)
	defer cancel()
	instData, err := s.instancesDB.ListByState(ctx, []state.InstanceState{state.InstanceStateFailed, state.InstanceStateTerminated, state.InstanceStateProvisioned})
	if err != nil {
		span.AddEvent("list instances failed")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		logger.Errorw(fmt.Sprintf("Can't continue handling instances due to fail to list instances: %s", err.Error()), "error", err)
		return
	}
	cleanupList := make([]int, 0)
	var wg sync.WaitGroup
	for _, d := range instData {
		wg.Add(1)
		go func(info state.InstanceInfo) {
			defer wg.Done()
			ctx, instSpan := otel.Tracer("fleet").Start(spanCtx, "scheduler.ec2_handle_idle.instance")
			defer instSpan.End()
			instSpan.SetAttributes(attribute.String("ec2_aws_id", info.AwsID.String))
			stateExpired := info.Updated.Add(time.Duration(MaxDaysInIdleState) * 24 * time.Hour).Before(time.Now())
			switch info.State {
			case state.InstanceStateProvisioned:
				readinessExpired := info.Updated.Add(time.Duration(readinessTimeout) * time.Millisecond).Before(time.Now())
				if !readinessExpired {
					break
				}
				err = s.instancesDB.UpdateState(ctx, []int{info.ID}, state.InstanceStateFailed)
				if err != nil {
					// if we can't update the state we still want to treat instance as failed, so we still fallthrough
					logger.Error("Fail to update instance state to failed: ", info.ID, err)
				}
				fallthrough
			case state.InstanceStateFailed:
				var ec2Err error
				if stateExpired {
					_, ec2Err = s.ec2.TerminateInstances(ctx, &awsEC2SDK.TerminateInstancesInput{
						InstanceIds: []string{info.AwsID.String},
					})
				} else {
					// we don't want failed instance to be running, but we want to keep for a while in debug purpose
					_, ec2Err = s.ec2.StopInstances(ctx, &awsEC2SDK.StopInstancesInput{
						InstanceIds: []string{info.AwsID.String},
					})
				}
				forceCleanup := false
				if ec2Err != nil {
					var genErr *smithy.GenericAPIError
					if errors.As(ec2Err, &genErr) && isEC2ApiKnownFailureErrCode(genErr.Code) {
						// Instance is already terminated or gone. Need to clean up it from database
						logger.Debugw(fmt.Sprintf("Fail to stop instance due to its state: %s", genErr.Code), "error", genErr, "aws_id", info.AwsID)
						forceCleanup = true
					} else {
						// Unexpected error. Probably transient error. We should do nothing. Scheduler will try again later.
						instSpan.AddEvent("EC2 API stop instance failed")
						instSpan.RecordError(ec2Err)
						instSpan.SetStatus(otelCodes.Error, "fail")
						instSpan.SetAttributes(attribute.Bool("unexpected_error", true))
						logger.Errorw(fmt.Sprintf("Fail from EC2 API Stop instance: %s", ec2Err.Error()), "error", ec2Err, "aws_id", info.AwsID)
						return
					}
				}
				if stateExpired || forceCleanup {
					cleanupList = append(cleanupList, info.ID)
				}
			case state.InstanceStateTerminated:
				if stateExpired {
					cleanupList = append(cleanupList, info.ID)
				}
			}
			instSpan.SetStatus(otelCodes.Ok, "success")
		}(d)
	}
	wg.Wait()
	if len(cleanupList) > 0 {
		err = s.instancesDB.Delete(ctx, cleanupList)
		if err != nil {
			span.AddEvent("fail to delete instances from database")
			span.RecordError(err)
			logger.Errorw(fmt.Sprintf("Fail to delete instances from database': %s", err.Error()), "error", err, "ids", cleanupList)
			span.SetStatus(otelCodes.Error, "fail")
			return
		}
	}
	span.SetStatus(otelCodes.Ok, "success")
	logger.Info("Scheduled handler for idle ec2 is done")
}

func isEC2ApiKnownFailureErrCode(code string) bool {
	return code == "InvalidInstanceID.NotFound" || code == "InvalidInstanceID.Malformed" || code == "IncorrectInstanceState"
}
