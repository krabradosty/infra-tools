package state

import (
	"context"
	"database/sql"
	"github.com/jmoiron/sqlx"
	"github.com/pkg/errors"
	"go.uber.org/zap"
)

type IdentityRole string

const (
	IdentityRoleAdmin    IdentityRole = "admin"
	IdentityRoleCICD     IdentityRole = "cicd"
	IdentityRoleEngineer IdentityRole = "engineer"
)

type Engineers struct {
	logger *zap.SugaredLogger
	db     *sqlx.DB
}

func NewEngineers(l *zap.SugaredLogger, db *sqlx.DB) *Engineers {
	return &Engineers{logger: l, db: db}
}

func (e Engineers) Create(ctx context.Context, name, email, password string) (int, error) {
	var id int
	err := e.db.GetContext(ctx, &id,
		"INSERT INTO engineers (name, email, password) VALUES ($1, $2, crypt($3, gen_salt('bf', 8))) RETURNING id",
		name, email, password)
	if err != nil {
		return id, errors.Wrap(err, "create new engineer query failed")
	}
	e.logger.Debugw("Create new engineer ended successfully ", "engineer_id", id)
	return id, nil
}

// returns id (int) if identity passed authentication
// -1 if not
// error if something went wrong
func (e Engineers) Authenticate(ctx context.Context, email, password string) (int, error) {
	var id int
	err := e.db.GetContext(ctx, &id,
		"SELECT id FROM engineers WHERE email = lower($1) AND password = crypt($2, password)",
		email, password)
	if err != nil {
		if err == sql.ErrNoRows {
			return -1, nil
		}
		return -1, errors.Wrap(err, "authenticate engineer")
	}
	return id, nil
}
