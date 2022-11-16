package state

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	"github.com/pkg/errors"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"time"
)

type InstanceState string

const (
	InstanceStateRunning     InstanceState = "running"
	InstanceStateStopped     InstanceState = "stopped"
	InstanceStateFailed      InstanceState = "failed"
	InstanceStateTerminated  InstanceState = "terminated"
	InstanceStateInitialized InstanceState = "initialized"
	InstanceStateProvisioned InstanceState = "provisioned"
)

// InstanceRunningStates **constant** includes states that count as running for
// 1. instance limit
// 2. displaying only running instances in list without --all
var InstanceRunningStates = []InstanceState{InstanceStateRunning, InstanceStateProvisioned, InstanceStateInitialized, InstanceStateStopped}

type DevEnvInstances struct {
	logger *zap.SugaredLogger
	db     *sqlx.DB
}

type InstanceInfo struct {
	ID         int            `db:"id"`
	Name       string         `db:"name"`
	AwsID      sql.NullString `db:"aws_id"`
	PrivateIP  sql.NullString `db:"private_ip"`
	OwnerID    int            `db:"owner"`
	OwnerEmail string         `db:"owner_email"`
	State      InstanceState  `db:"state"`
	Updated    time.Time      `db:"updated"`
}

func NewDevEnvInstances(l *zap.SugaredLogger, db *sqlx.DB) *DevEnvInstances {
	return &DevEnvInstances{logger: l, db: db}
}

func (inst DevEnvInstances) Init(ctx context.Context, name string, engineerID int) (int, error) {
	spanCtx, span := otel.Tracer("fleet").Start(ctx, "db.instances.init",
		trace.WithAttributes(attribute.Int("user_id", engineerID)))
	defer span.End()

	row := inst.db.QueryRowContext(spanCtx,
		"INSERT INTO instances (name, owner, state) VALUES ($1, $2, $3) RETURNING id",
		name, engineerID, InstanceStateInitialized)
	var id int
	if err := row.Scan(&id); err != nil {
		return id, errors.Wrap(err, "init new instance query failed")
	}
	inst.logger.Debugw("Init new instance ended successfully", "instance_id", id, "user_id", engineerID)
	return id, nil
}

func (inst DevEnvInstances) AddDetails(ctx context.Context, id int, awsID, privateIP string) error {
	spanCtx, span := otel.Tracer("fleet").Start(ctx, "db.instances.addDetails",
		trace.WithAttributes(attribute.Int("instance_id", id)))
	defer span.End()

	r, err := inst.db.ExecContext(spanCtx,
		"UPDATE instances SET aws_id = $1, private_ip = $2, state = $3 WHERE id = $4",
		awsID, privateIP, InstanceStateProvisioned, id)
	if err != nil {
		return errors.Wrap(err, "add instance details query failed")
	}
	n, err := r.RowsAffected()
	if err != nil {
		return errors.Wrap(err, "add instance details RowsAffected")
	}
	if n != 1 {
		return errors.New(fmt.Sprintf("add instance details expected to udpate 1 row, but actually affected %d", n))
	}
	inst.logger.Debugw("Add instance details ended successfully", "instance_id", id)
	return nil
}

func (inst DevEnvInstances) UpdateState(ctx context.Context, ids []int, state InstanceState) error {
	if len(ids) == 0 {
		return errors.New("instances UpdateState: ids can't be empty")
	}
	spanCtx, span := otel.Tracer("fleet").Start(ctx, "db.instances.updateState",
		trace.WithAttributes(attribute.IntSlice("instance_ids", ids)))
	defer span.End()

	r, err := inst.db.ExecContext(spanCtx, "UPDATE instances SET state = $1 WHERE id = any($2)",
		state, pq.Array(ids))
	if err != nil {
		return errors.Wrap(err, "update instance state query failed")
	}
	_, err = r.RowsAffected()
	if err != nil {
		return errors.Wrap(err, "update instance state RowsAffected")
	}
	inst.logger.Debugw("Update instances state ended successfully", "instance_ids", ids, "state", state)
	return nil
}

func (inst DevEnvInstances) Get(ctx context.Context, id int) (*InstanceInfo, error) {
	spanCtx, span := otel.Tracer("fleet").Start(ctx, "db.instances.get",
		trace.WithAttributes(attribute.Int("instance_id", id)))
	defer span.End()

	instInfo := new(InstanceInfo)
	err := inst.db.GetContext(spanCtx, instInfo,
		`SELECT instances.id as id, instances.name as name, aws_id, private_ip, owner, email as owner_email, state  FROM instances INNER JOIN engineers ON instances.owner = engineers.id
		WHERE instances.id = $1`, id)
	if err != nil {
		return nil, errors.Wrap(err, "Get instance query failed")
	}
	inst.logger.Debugw("Get instance ended successfully", "instance_id", id)
	return instInfo, nil
}

func (inst DevEnvInstances) GetByAWSID(ctx context.Context, awsID string) (*InstanceInfo, error) {
	spanCtx, span := otel.Tracer("fleet").Start(ctx, "db.instances.getByAWSID",
		trace.WithAttributes(attribute.String("aws_id", awsID)))
	defer span.End()

	instInfo := new(InstanceInfo)
	err := inst.db.GetContext(spanCtx, instInfo,
		`SELECT instances.id as id, instances.name as name, aws_id, private_ip, owner, email as owner_email, state  FROM instances INNER JOIN engineers ON instances.owner = engineers.id
		WHERE aws_id = $1`, awsID)
	if err != nil {
		return nil, errors.Wrap(err, "Get instance by aws id query failed")
	}
	inst.logger.Debugw("Get instance by aws id ended successfully", "aws_id", awsID)
	return instInfo, nil
}

func (inst DevEnvInstances) List(ctx context.Context, engineerID int) ([]InstanceInfo, error) {
	spanCtx, span := otel.Tracer("fleet").Start(ctx, "db.instances.list",
		trace.WithAttributes(attribute.Int("user_id", engineerID)))
	defer span.End()

	info := make([]InstanceInfo, 0, 1)
	err := inst.db.SelectContext(spanCtx, &info,
		`SELECT instances.id as id, instances.name as name, aws_id, private_ip, email as owner_email, "state" FROM instances INNER JOIN engineers ON instances.owner = engineers.id
		WHERE engineers.id = $1`, engineerID)
	if err != nil {
		return nil, errors.Wrap(err, "List instances query failed")
	}
	inst.logger.Debugw("List instances ended successfully", "user_id", engineerID)
	return info, nil
}

func (inst DevEnvInstances) ListByState(ctx context.Context, states ...InstanceState) ([]InstanceInfo, error) {
	spanCtx, span := otel.Tracer("fleet").Start(ctx, "db.instances.listByState")
	defer span.End()

	info := make([]InstanceInfo, 0)
	err := inst.db.SelectContext(spanCtx, &info,
		`SELECT id, name, aws_id, private_ip, state, updated FROM instances
		WHERE state = any($1)`, pq.Array(states))
	if err != nil {
		return nil, errors.Wrap(err, "ListByState instances query failed")
	}
	inst.logger.Debugw("ListByState instances ended successfully")
	return info, nil
}

func (inst DevEnvInstances) ListHumanByState(ctx context.Context, states ...InstanceState) ([]InstanceInfo, error) {
	spanCtx, span := otel.Tracer("fleet").Start(ctx, "db.instances.listHumanByState")
	defer span.End()

	info := make([]InstanceInfo, 0, 1)
	err := inst.db.SelectContext(spanCtx, &info,
		`SELECT i.id, i.name, i.aws_id, i.private_ip, i.state FROM instances as i INNER JOIN engineers as e ON i.owner = e.id
		WHERE i.state = any($1) and e.role = any($2)`, pq.Array(states), pq.Array([]IdentityRole{IdentityRoleAdmin, IdentityRoleEngineer}))
	if err != nil {
		return nil, errors.Wrap(err, "ListHumanByState instances query failed")
	}
	inst.logger.Debugw("ListHumanByState instances ended successfully")
	return info, nil
}

func (inst DevEnvInstances) CountRunning(ctx context.Context, engineerID int) (int, error) {
	spanCtx, span := otel.Tracer("fleet").Start(ctx, "db.instances.countRunning",
		trace.WithAttributes(attribute.Int("engineerID", engineerID)))
	defer span.End()

	var count int
	err := inst.db.GetContext(spanCtx, &count, "SELECT COUNT(id) FROM instances WHERE owner = $1 and state = any($2)", engineerID, pq.Array(InstanceRunningStates))
	if err != nil {
		return 0, err
	}
	inst.logger.Debugw("Count running instances ended successfully", "user_id", engineerID)
	return count, nil
}

func (inst DevEnvInstances) Delete(ctx context.Context, ids []int) error {
	if len(ids) == 0 {
		return errors.New("instances Delete: ids can't be empty")
	}
	spanCtx, span := otel.Tracer("fleet").Start(ctx, "db.instances.delete",
		trace.WithAttributes(attribute.IntSlice("instance_ids", ids)))
	defer span.End()

	r, err := inst.db.ExecContext(spanCtx, "DELETE from instances WHERE id = any($1)", pq.Array(ids))
	if err != nil {
		return errors.Wrap(err, "delete instances query failed")
	}
	_, err = r.RowsAffected()
	if err != nil {
		return errors.Wrap(err, "delete instances RowsAffected")
	}
	inst.logger.Debugw("Delete instances ended successfully", "instance_ids", ids)
	return nil
}
