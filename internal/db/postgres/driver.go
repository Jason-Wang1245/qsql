// Package postgres implements the qsql db.Driver for PostgreSQL using pgx.
package postgres

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgconn/ctxwatch"
	"github.com/jackc/pgx/v5/pgxpool"

	"qsql/internal/db"
)

func init() { db.Register(Driver{}) }

// Driver is the PostgreSQL driver.
type Driver struct{}

func (Driver) Name() string     { return "postgres" }
func (Driver) DefaultPort() int { return 5432 }
func (Driver) SSLModes() []string {
	return []string{"prefer", "disable", "allow", "require", "verify-ca", "verify-full"}
}

// ParseURL parses postgres://user:pass@host:port/db?sslmode=... into a ConnConfig.
func (d Driver) ParseURL(raw string) (db.ConnConfig, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil {
		return db.ConnConfig{}, err
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		return db.ConnConfig{}, fmt.Errorf("expected postgres:// or postgresql:// URL, got %q", u.Scheme+"://")
	}
	c := db.ConnConfig{Driver: d.Name(), Host: u.Hostname(), Port: d.DefaultPort(), SSLMode: "prefer"}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil {
			return db.ConnConfig{}, fmt.Errorf("invalid port %q", p)
		}
		c.Port = n
	}
	if u.User != nil {
		c.User = u.User.Username()
		c.Password, _ = u.User.Password()
	}
	c.Database = strings.TrimPrefix(u.Path, "/")
	if m := u.Query().Get("sslmode"); m != "" {
		c.SSLMode = m
	}
	if c.Host == "" {
		c.Host = "localhost"
	}
	return c, nil
}

// DSN builds a connection URL from a ConnConfig, escaping credentials.
func DSN(c db.ConnConfig) string {
	u := url.URL{Scheme: "postgres", Host: c.Host}
	if c.Port != 0 {
		u.Host = c.Host + ":" + strconv.Itoa(c.Port)
	}
	if c.User != "" {
		if c.Password != "" {
			u.User = url.UserPassword(c.User, c.Password)
		} else {
			u.User = url.User(c.User)
		}
	}
	u.Path = "/" + c.Database
	q := url.Values{}
	if c.SSLMode != "" {
		q.Set("sslmode", c.SSLMode)
	}
	q.Set("connect_timeout", "10")
	q.Set("application_name", "qsql")
	u.RawQuery = q.Encode()
	return u.String()
}

func (Driver) Open(ctx context.Context, c db.ConnConfig) (db.Conn, error) {
	cfg, err := pgxpool.ParseConfig(DSN(c))
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 4
	// Cancel queries server-side on context cancel instead of killing the socket.
	cfg.ConnConfig.BuildContextWatcherHandler = func(pc *pgconn.PgConn) ctxwatch.Handler {
		return &pgconn.CancelRequestContextWatcherHandler{Conn: pc, DeadlineDelay: 5 * time.Second}
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &Conn{pool: pool}, nil
}

// Conn is an open PostgreSQL session. User queries run on one dedicated
// connection so session state (SET, BEGIN, temp tables) persists between them;
// metadata and staged changes use the pool.
type Conn struct {
	pool *pgxpool.Pool
	mu   sync.Mutex
	user *pgxpool.Conn
}

func (c *Conn) Dialect() db.Dialect { return Dialect{} }

func (c *Conn) Close() {
	c.mu.Lock()
	if c.user != nil {
		c.user.Release()
		c.user = nil
	}
	c.mu.Unlock()
	c.pool.Close()
}

// userConn returns the dedicated session connection, reacquiring it if it died.
// Caller must hold c.mu.
func (c *Conn) userConn(ctx context.Context) (*pgxpool.Conn, error) {
	if c.user != nil && c.user.Conn().IsClosed() {
		c.user.Release()
		c.user = nil
	}
	if c.user == nil {
		pc, err := c.pool.Acquire(ctx)
		if err != nil {
			return nil, err
		}
		c.user = pc
	}
	return c.user, nil
}
