package proto

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"crestload/internal/exec"
	"crestload/internal/model"
)

// openPostgresPool is the production pool opener. It does not connect until the
// first query.
func openPostgresPool(_ exec.PostgresConfig, dsn string) (sqlPool, error) {
	// sql.Open only records driver/DSN; pgx validates on first use.
	db, _ := sql.Open("pgx", dsn)
	return db, nil
}

// buildPostgresDSN converts the structured config into a pgx URL DSN.
func buildPostgresDSN(cfg exec.PostgresConfig) string {
	query := url.Values{}
	for k, v := range cfg.Params {
		query.Set(k, v)
	}
	sslMode := cfg.SSLMode
	if sslMode == "" {
		sslMode = "disable"
	}
	query.Set("sslmode", sslMode)
	if _, ok := query["application_name"]; !ok {
		query.Set("application_name", "crestload")
	}
	if cfg.DialTimeout > 0 {
		query.Set("connect_timeout", strconv.Itoa(int(cfg.DialTimeout/time.Second)))
	}
	auth := url.UserPassword(cfg.User, cfg.Password)
	return "postgres://" + auth.String() + "@" + net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)) +
		"/" + url.PathEscape(cfg.Database) + "?" + query.Encode()
}

// doPostgres executes one PostgreSQL query or exec statement.
func (v *VU) doPostgres(ctx context.Context, req *exec.ProtocolRequest, conn exec.Connection) *exec.HTTPResponse {
	pool, err := v.rt.postgresPool(conn)
	if err != nil {
		return generatorFailed("postgres_pool", err)
	}
	sqlReq := req.SQL
	if sqlReq == nil {
		return generatorFailed("postgres_request", fmt.Errorf("missing postgres request"))
	}
	start := time.Now()
	switch sqlReq.Mode {
	case "exec":
		res, err := pool.ExecContext(ctx, sqlReq.Query, sqlReq.Args...)
		if err != nil {
			return sqlFailed(ctx, err, "postgres_exec", time.Since(start), req, sqlReq)
		}
		out := mysqlExecResult{}
		if n, err := res.RowsAffected(); err == nil {
			out.RowsAffected = n
		}
		if id, err := res.LastInsertId(); err == nil {
			out.LastInsertID = id
		}
		return jsonResponse(out, time.Since(start), req, len(sqlReq.Query))
	case "query", "":
		rows, err := pool.QueryContext(ctx, sqlReq.Query, sqlReq.Args...)
		if err != nil {
			return sqlFailed(ctx, err, "postgres_query", time.Since(start), req, sqlReq)
		}
		defer rows.Close()
		columns, err := v.rt.deps.columns(rows)
		if err != nil {
			return sqlFailed(ctx, err, "postgres_columns", time.Since(start), req, sqlReq)
		}
		result := mysqlQueryResult{Columns: columns}
		maxRows := sqlReq.MaxRows
		if maxRows <= 0 {
			maxRows = 100
		}
		values := make([]any, len(columns))
		dest := make([]any, len(columns))
		for i := range values {
			dest[i] = &values[i]
		}
		for rows.Next() {
			if err := v.rt.deps.scan(rows, dest...); err != nil {
				return sqlFailed(ctx, err, "postgres_scan", time.Since(start), req, sqlReq)
			}
			if !req.Capture {
				result.RowCount++
				continue
			}
			row := make(map[string]any, len(columns))
			for i, col := range columns {
				row[col] = mysqlValue(values[i])
			}
			result.Rows = append(result.Rows, row)
			result.RowCount++
			if len(result.Rows) >= maxRows {
				result.Truncated = true
				break
			}
		}
		if !result.Truncated {
			if err := rows.Err(); err != nil {
				return sqlFailed(ctx, err, "postgres_rows", time.Since(start), req, sqlReq)
			}
		}
		elapsed := time.Since(start)
		if !req.Capture {
			return &exec.HTTPResponse{Elapsed: elapsed, BytesOut: int64(len(sqlReq.Query)), Outcome: model.OutcomeSuccess}
		}
		return jsonResponse(result, elapsed, req, len(sqlReq.Query))
	default:
		return generatorFailed("postgres_mode", fmt.Errorf("unsupported postgres mode %q", sqlReq.Mode))
	}
}
