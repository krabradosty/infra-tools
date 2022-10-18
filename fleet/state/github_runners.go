package state

import (
	"context"
	"github.com/jmoiron/sqlx"
	"github.com/pkg/errors"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
)

type GithubRunners struct {
	logger *zap.SugaredLogger
	db     *sqlx.DB
}

type RunnerInfo struct {
	JobID     int    `db:"job_id"`
	AwsID     string `db:"aws_id"`
	AccountID string `db:"account_id"`
}

func NewGithubRunners(l *zap.SugaredLogger, db *sqlx.DB) *GithubRunners {
	return &GithubRunners{logger: l, db: db}
}

func (g GithubRunners) Add(ctx context.Context, awsID string, jobID int, accountID string) error {
	spanCtx, span := otel.Tracer("fleet").Start(ctx, "db.githubRunners.add",
		trace.WithAttributes(attribute.String("aws_id", awsID), attribute.Int("job_id", jobID), attribute.String("account_id", accountID)))
	defer span.End()

	_, err := g.db.ExecContext(spanCtx,
		"INSERT INTO github_runners (job_id, aws_id, account_id) VALUES ($1, $2, $3)", jobID, awsID, accountID)
	if err != nil {
		return err
	}
	g.logger.Debugw("Add new github runner ended successfully", "job_id", jobID, "aws_id", awsID, "account_id", accountID)
	return nil
}

func (g GithubRunners) Get(ctx context.Context, jobID int) (*RunnerInfo, error) {
	spanCtx, span := otel.Tracer("fleet").Start(ctx, "db.githubRunners.get",
		trace.WithAttributes(attribute.Int("job_id", jobID)))
	defer span.End()

	runnerInfo := new(RunnerInfo)
	err := g.db.GetContext(spanCtx, runnerInfo,
		`SELECT job_id, aws_id, account_id FROM github_runners WHERE job_id=$1`, jobID)
	if err != nil {
		return nil, errors.Wrap(err, "get github runner query failed")
	}
	g.logger.Debugw("Get github runner ended successfully", "job_id", jobID)
	return runnerInfo, nil
}
