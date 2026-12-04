package proto

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/go-sql-driver/mysql"

	"crestload/internal/exec"
	"crestload/internal/model"
)

// openMySQLPool is the production pool opener. It does not connect until the
// first query.
func openMySQLPool(_ exec.MySQLConfig, dsn string) (sqlPool, error) {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	return db, nil
}

// buildMySQLDSN converts the structured config into a go-sql-driver DSN.
func buildMySQLDSN(cfg exec.MySQLConfig) string {
	c := mysql.NewConfig()
	c.User = cfg.User
	c.Passwd = cfg.Password
	c.Net = "tcp"
	c.Addr = net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	c.DBName = cfg.Database
	c.Timeout = cfg.DialTimeout
	c.ParseTime = true
	c.Params = map[string]string{}
	for k, v := range cfg.Params {
		c.Params[k] = v
	}
	if _, ok := c.Params["charset"]; !ok {
		c.Params["charset"] = "utf8mb4"
	}
	switch cfg.TLS {
	case "true":
		c.TLSConfig = "true"
	case "skip-verify":
		c.TLSConfig = "skip-verify"
	}
	return c.FormatDSN()
}

type mysqlQueryResult struct {
	Columns   []string         `json:"columns"`
	Rows      []map[string]any `json:"rows"`
	RowCount  int              `json:"row_count"`
	Truncated bool             `json:"truncated"`
}

type mysqlExecResult struct {
	RowsAffected int64 `json:"rows_affected"`
	LastInsertID int64 `json:"last_insert_id"`
}

func (v *VU) doMySQL(ctx context.Context, req *exec.ProtocolRequest, conn exec.Connection) *exec.HTTPResponse {
	pool, err := v.rt.mysqlPool(conn)
	if err != nil {
		return generatorFailed("mysql_pool", err)
	}
	sqlReq := req.SQL
	if sqlReq == nil {
		return generatorFailed("mysql_request", errors.New("missing mysql request"))
	}
	start := time.Now()
	switch sqlReq.Mode {
	case "exec":
		res, err := pool.ExecContext(ctx, sqlReq.Query, sqlReq.Args...)
		if err != nil {
			return sqlFailed(ctx, err, "mysql_exec", time.Since(start), req, sqlReq)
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
			return sqlFailed(ctx, err, "mysql_query", time.Since(start), req, sqlReq)
		}
		defer rows.Close()
		columns, err := v.rt.deps.columns(rows)
		if err != nil {
			return sqlFailed(ctx, err, "mysql_columns", time.Since(start), req, sqlReq)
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
				return sqlFailed(ctx, err, "mysql_scan", time.Since(start), req, sqlReq)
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
				return sqlFailed(ctx, err, "mysql_rows", time.Since(start), req, sqlReq)
			}
		}
		elapsed := time.Since(start)
		if !req.Capture {
			return &exec.HTTPResponse{Elapsed: elapsed, BytesOut: int64(len(sqlReq.Query)), Outcome: model.OutcomeSuccess}
		}
		return jsonResponse(result, elapsed, req, len(sqlReq.Query))
	default:
		return generatorFailed("mysql_mode", fmt.Errorf("unsupported mysql mode %q", sqlReq.Mode))
	}
}

func sqlFailed(ctx context.Context, err error, prefix string, elapsed time.Duration, req *exec.ProtocolRequest, sqlReq *exec.SQLRequest) *exec.HTTPResponse {
	class, outcome := classifyExecError(ctx, err, prefix)
	if outcome == model.OutcomeSuccess {
		return &exec.HTTPResponse{Elapsed: elapsed, Outcome: model.OutcomeSuccess}
	}
	res := &exec.HTTPResponse{
		Elapsed: elapsed, Err: err, ErrorClass: class, Outcome: outcome,
		BytesOut: int64(len(sqlReq.Query)),
	}
	return res
}

func jsonResponse(value any, elapsed time.Duration, req *exec.ProtocolRequest, bytesOut int) *exec.HTTPResponse {
	res := &exec.HTTPResponse{
		Elapsed: elapsed, BytesOut: int64(bytesOut), Outcome: model.OutcomeSuccess,
	}
	if req.Capture {
		body := marshalJSON(value)
		res.Body = body
		res.BytesIn = int64(len(body))
	}
	return res
}

func marshalJSON(value any) []byte {
	body, _ := json.Marshal(value)
	return body
}

func mysqlValue(value any) any {
	switch v := value.(type) {
	case nil:
		return nil
	case []byte:
		return string(v)
	case time.Time:
		return v.Format(time.RFC3339Nano)
	default:
		return v
	}
}
