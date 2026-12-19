package check

import (
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/redis/go-redis/v9"

	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

var profileName = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,62}$`)

func ValidProfileName(name string) bool { return profileName.MatchString(name) }

var errInvalidDatabaseProfile = errors.New("invalid database connection profile")
var errDatabaseUnavailable = errors.New("database connection or ping failed")

type monitorDial = func(context.Context, string, string) (net.Conn, error)

func runDatabase(ctx context.Context, m store.Monitor, dialer *safenet.Dialer) Outcome {
	start := time.Now()
	if !ValidProfileName(m.Target) {
		return down(errInvalidDatabaseProfile, nil, start)
	}
	details := map[string]any{"profile": m.Target}
	key := "CROWSNEST_MONITOR_" + strings.ToUpper(m.Type) + "_" + m.Target
	dsn := os.Getenv(key)
	if dsn == "" {
		return down(fmt.Errorf("connection profile %s is not set on the worker", key), details, start)
	}
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		if network != "tcp" && network != "tcp4" && network != "tcp6" {
			return nil, errInvalidDatabaseProfile
		}
		return dialer.DialContext(ctx, network, addr)
	}

	var err error
	switch m.Type {
	case "postgres":
		err = pingPostgres(ctx, dsn, dial)
	case "mysql":
		err = pingMySQL(ctx, dsn, dial)
	case "redis":
		err = pingRedis(ctx, dsn, dial)
	}
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return down(err, details, start)
	}
	return up(details, start)
}

func pingPostgres(ctx context.Context, dsn string, dial monitorDial) error {
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		return errInvalidDatabaseProfile
	}
	cfg.DialFunc = dial
	// Resolve through the safe dialer so it can validate every address.
	cfg.LookupFunc = func(_ context.Context, host string) ([]string, error) {
		return []string{host}, nil
	}
	conn, err := pgconn.ConnectConfig(ctx, cfg)
	if err != nil {
		return errDatabaseUnavailable
	}
	defer conn.Close(ctx)
	if err := conn.Ping(ctx); err != nil {
		return errDatabaseUnavailable
	}
	return nil
}

func pingMySQL(ctx context.Context, dsn string, dial monitorDial) error {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return errInvalidDatabaseProfile
	}
	cfg.DialFunc = dial
	cfg.Logger = &mysql.NopLogger{}
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return errInvalidDatabaseProfile
	}
	db := sql.OpenDB(connector)
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return errDatabaseUnavailable
	}
	return nil
}

func pingRedis(ctx context.Context, dsn string, dial monitorDial) error {
	opts, err := redis.ParseURL(dsn)
	if err != nil {
		return errInvalidDatabaseProfile
	}
	opts.ContextTimeoutEnabled = true
	opts.MaxRetries = -1
	opts.DialerRetries = 1
	opts.DisableIdentity = true
	opts.Dialer = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if opts.TLSConfig == nil {
			return dial(ctx, network, addr)
		}
		conn, err := dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		tlsConn := tls.Client(conn, opts.TLSConfig)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return nil, err
		}
		return tlsConn, nil
	}
	client := redis.NewClient(opts)
	defer client.Close()
	if err := client.Ping(ctx).Err(); err != nil {
		return errDatabaseUnavailable
	}
	return nil
}
