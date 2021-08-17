package state

import (
	"context"
	"database/sql"
	"github.com/jmoiron/sqlx"
	"github.com/pkg/errors"
	"go.uber.org/zap"
)

type Engineer struct {
	logger *zap.SugaredLogger
	db     *sqlx.DB
}

func NewEngineer(l *zap.SugaredLogger, db *sqlx.DB) *Engineer {
	return &Engineer{logger: l, db: db}
}

func (e Engineer) Create(ctx context.Context, name, email, password string) error {

	r, err := e.db.ExecContext(ctx,
		"INSERT INTO engineers (name, email, password) VALUES ($1, $2, crypt($3, gen_salt('bf', 8)))",
		name, email, password)
	if err != nil {
		return errors.Wrap(err, "create new engineer query")
	}
	n, err := r.RowsAffected()
	if err != nil {
		return errors.Wrap(err, "create new engineer RowsAffected")
	}
	e.logger.Debugf("Create new engineer ended successfully, number of inserted rows: %d", n)
	return nil
}

// returns true if identity passed authentication
// false if not
// error if something went wrong
func (e Engineer) Authenticate(ctx context.Context, email, password string) (bool, error) {
	rows := e.db.QueryRowContext(ctx,
		"SELECT id FROM engineers WHERE email = lower($1) AND password = crypt($2, password)",
		email, password)
	var id int
	if err := rows.Scan(&id); err != nil {
		if err == sql.ErrNoRows {
			return false, nil
		}
		return false, errors.Wrap(err, "authenticate engineer")
	}
	return true, nil
}
