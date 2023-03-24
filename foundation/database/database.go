// Package database provides support for access the database.
package database

import (
	"context"
	"fmt"
	"github.com/golang-migrate/migrate/v4"
	"github.com/uptrace/opentelemetry-go-extra/otelsqlx"
	"net/url"
	"strings"

	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq" // The database driver in use.
)

type Config struct {
	Host     string `yaml:"host"`
	DB       string `yaml:"db"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	Ssl      bool   `yaml:"ssl"`
}

// Open knows how to open a database connection based on the configuration.
func Open(cfg Config) (*sqlx.DB, error) {
	sslMode := "disable"
	if cfg.Ssl {
		sslMode = "require"
	}

	q := make(url.Values)
	q.Set("sslmode", sslMode)
	q.Set("timezone", "utc")

	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(cfg.User, cfg.Password),
		Host:     cfg.Host,
		Path:     cfg.DB,
		RawQuery: q.Encode(),
	}

	db, err := otelsqlx.Open("postgres", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	return db, nil
}

// StatusCheck returns nil if it can successfully talk to the database. It
// returns a non-nil error otherwise.
func StatusCheck(ctx context.Context, db *sqlx.DB) error {
	// Run a simple query to determine connectivity. The db has a "Ping" method
	// but it can false-positive when it was previously able to talk to the
	// database but the database has since gone away. Running this query forces a
	// round trip to the database.
	const q = `SELECT true`
	var tmp bool
	return db.QueryRowContext(ctx, q).Scan(&tmp)
}

// Log provides a pretty print version of the query and parameters.
func Log(query string, args ...interface{}) string {
	for i, arg := range args {
		n := fmt.Sprintf("$%d", i+1)

		var a string
		switch v := arg.(type) {
		case string:
			a = fmt.Sprintf("%q", v)
		case []byte:
			a = string(v)
		case []string:
			a = strings.Join(v, ",")
		default:
			a = fmt.Sprintf("%v", v)
		}

		query = strings.Replace(query, n, a, 1)
		query = strings.Replace(query, "\t", "", -1)
		query = strings.Replace(query, "\n", " ", -1)
	}

	return query
}

// returns false if no migrations were run (due to no change or error)
// returns true if migrations completed successfully
func Migrate(conf Config, path string) (bool, error) {
	sslmode := "disable"
	if conf.Ssl {
		sslmode = "require"
	}
	dbURL := fmt.Sprintf("postgres://%s:%s@%s/%s?sslmode=%s",
		conf.User, conf.Password, conf.Host, conf.DB, sslmode)
	m, err := migrate.New(
		path,
		dbURL)
	if err != nil {
		return false, err
	}
	defer func(m *migrate.Migrate) {
		_, _ = m.Close()
	}(m)
	if err := m.Up(); err != nil {
		if err.Error() != "no change" {
			return false, err
		}
		return false, nil
	}
	return true, nil
}
