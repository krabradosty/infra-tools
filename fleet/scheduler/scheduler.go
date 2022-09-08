package scheduler

import (
	"context"
	"fmt"
	awsEC2SDK "github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/go-co-op/gocron"
	"github.com/jmoiron/sqlx"
	"go.opentelemetry.io/otel"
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
	instData, err := s.instancesDB.ListByState(ctx, []state.InstanceState{state.InstanceStateRunning})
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
			_, err := s.ec2.StopInstances(ctx, &awsEC2SDK.StopInstancesInput{
				InstanceIds: []string{info.AwsID.String},
			})
			if err != nil {
				span.AddEvent("EC2 API stop instance failed")
				span.RecordError(err)
				logger.Errorw(fmt.Sprintf("Fail from EC2 API Stop instance: %s", err.Error()), "error", err, "aws_id", info.AwsID)
				failList = append(failList, info.ID)
			} else {
				successList = append(successList, info.ID)
			}
			wg.Done()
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
	// TODO potential source of pain. Currently we follow naive solution - if EC2 API returns error for any reason,
	// we fail an instance. If transient errors will happen often, developers will be unhappy
	if len(failList) > 0 {
		err = s.instancesDB.UpdateState(ctx, failList, state.InstanceStateFailed)
		if err != nil {
			span.AddEvent("fail to update state to 'failed'")
			span.RecordError(err)
			logger.Errorw(fmt.Sprintf("Fail to update state to 'failed': %s", err.Error()), "error", err, "ids", failList)
		}
	}
	logger.Info("Scheduled instance stop finished")
}
