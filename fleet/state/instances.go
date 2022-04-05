package state

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	"github.com/pkg/errors"
	"go.uber.org/zap"
)

// InstanceRunningStates **constant** includes states that count as running for
// 1. instance limit
// 2. displaying only running instances in list without --all
var InstanceRunningStates = []string{"running", "provisioned", "initialized", "stopped"}

type Instances struct {
	logger *zap.SugaredLogger
	db     *sqlx.DB
}

type InstanceInfo struct {
	ID         string         `db:"id"`
	Name       string         `db:"name"`
	AwsID      sql.NullString `db:"aws_id"`
	PrivateIP  sql.NullString `db:"private_ip"`
	OwnerID    int            `db:"owner"`
	OwnerEmail string         `db:"owner_email"`
	State      string         `db:"state"`
}

func NewInstances(l *zap.SugaredLogger, db *sqlx.DB) *Instances {
	return &Instances{logger: l, db: db}
}

func (inst Instances) Init(ctx context.Context, name string, engineerID int) (int, error) {
	row := inst.db.QueryRowContext(ctx,
		"INSERT INTO instances (name, owner, state) VALUES ($1, $2, 'initialized') RETURNING id",
		name, engineerID)
	var id int
	if err := row.Scan(&id); err != nil {
		return id, errors.Wrap(err, "init new instance query failed")
	}
	inst.logger.Debugw("Init new instance ended successfully", "instance_id", id)
	return id, nil
}

func (inst Instances) AddDetails(ctx context.Context, id int, awsID, privateIP string) error {
	r, err := inst.db.ExecContext(ctx,
		"UPDATE instances SET aws_id = $1, private_ip = $2, state = 'provisioned' WHERE id = $3",
		awsID, privateIP, id)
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

func (inst Instances) UpdateState(ctx context.Context, id int, state string) error {
	r, err := inst.db.ExecContext(ctx,
		"UPDATE instances SET state = $1 WHERE id = $2",
		state, id)
	if err != nil {
		return errors.Wrap(err, "update instance state query failed")
	}
	n, err := r.RowsAffected()
	if err != nil {
		return errors.Wrap(err, "update instance state RowsAffected")
	}
	if n != 1 {
		return errors.New(fmt.Sprintf("update instance state expected to udpate 1 row, but actually affected %d", n))
	}
	inst.logger.Debugw("Update instance state ended successfully", "instance_id", id)
	return nil
}

func (inst Instances) Get(ctx context.Context, id int) (*InstanceInfo, error) {
	instInfo := new(InstanceInfo)
	err := inst.db.GetContext(ctx, instInfo,
		`SELECT instances.id as id, instances.name as name, aws_id, private_ip, owner, email as owner_email, state  FROM instances INNER JOIN engineers ON instances.owner = engineers.id
		WHERE instances.id = $1`, id)
	if err != nil {
		return nil, errors.Wrap(err, "Get instance query failed")
	}
	return instInfo, nil
}

func (inst Instances) List(ctx context.Context, engineerID int) ([]InstanceInfo, error) {
	info := make([]InstanceInfo, 0, 1)
	err := inst.db.SelectContext(ctx, &info,
		`SELECT instances.id as id, instances.name as name, aws_id, private_ip, email as owner_email, "state" FROM instances INNER JOIN engineers ON instances.owner = engineers.id
		WHERE engineers.id = $1`, engineerID)
	if err != nil {
		return nil, errors.Wrap(err, "List instances query failed")
	}
	return info, nil
}

func (inst Instances) CountRunning(ctx context.Context, engineerID int) (int, error) {
	var count int
	err := inst.db.GetContext(ctx, &count, "SELECT COUNT(id) FROM instances WHERE owner = $1 and state = any($2)", engineerID, pq.Array(InstanceRunningStates))
	if err != nil {
		return 0, err
	}
	return count, nil
}
