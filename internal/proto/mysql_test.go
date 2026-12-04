package proto

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func mysqlRuntime(t *testing.T, pool sqlPool) (*Runtime, exec.Connection) {
	t.Helper()
	conns := testConnections(t)
	rt, err := newRuntime("run", conns, deps{openDB: func(exec.MySQLConfig, string) (sqlPool, error) { return pool, nil }})
	if err != nil {
		t.Fatal(err)
	}
	return rt, conns["db"]
}

func mysqlRequest(mode string, capture bool) *exec.ProtocolRequest {
	req := &exec.ProtocolRequest{Kind: exec.ProtocolMySQL, Connection: "db", Capture: capture}
	req.SQL = &exec.SQLRequest{Mode: mode, Query: "SELECT 1", MaxRows: 2}
	return req
}

func TestMySQLQueryCapturesRows(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rt, _ := mysqlRuntime(t, db)
	rows := sqlmock.NewRows([]string{"id", "name", "ts"}).
		AddRow([]byte("1"), "alice", time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)).
		AddRow(int64(2), nil, nil).
		AddRow(int64(3), "ignored", nil)
	mock.ExpectQuery("SELECT 1").WillReturnRows(rows)
	vu := rt.NewVU(1)
	resp := vu.Do(context.Background(), mysqlRequest("query", true))
	if resp.Outcome != model.OutcomeSuccess || resp.ErrorClass != "" {
		t.Fatalf("resp = %+v", resp)
	}
	if !strings.Contains(string(resp.Body), "alice") || !strings.Contains(string(resp.Body), "2026-01-02T03:04:05Z") || !strings.Contains(string(resp.Body), "truncated") {
		t.Fatalf("body = %s", resp.Body)
	}
	if !strings.Contains(string(resp.Body), "row_count") || !strings.Contains(string(resp.Body), "3") {
		t.Fatalf("row_count = %s", resp.Body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMySQLQueryDrainsWithoutCapture(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rt, _ := mysqlRuntime(t, db)
	mock.ExpectQuery("SELECT 1").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1).AddRow(2))
	vu := rt.NewVU(1)
	resp := vu.Do(context.Background(), mysqlRequest("query", false))
	if resp.Outcome != model.OutcomeSuccess || len(resp.Body) != 0 {
		t.Fatalf("resp = %+v", resp)
	}
}

func TestMySQLErrors(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rt, _ := mysqlRuntime(t, db)
	vu := rt.NewVU(1)

	mock.ExpectQuery("SELECT 1").WillReturnError(errors.New("syntax error"))
	if resp := vu.Do(context.Background(), mysqlRequest("query", true)); resp.Outcome != model.OutcomeTargetError || resp.ErrorClass != "mysql_query" {
		t.Fatalf("query error = %+v", resp)
	}
	mock.ExpectQuery("SELECT 1").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1).RowError(0, errors.New("read")))
	if resp := vu.Do(context.Background(), mysqlRequest("query", true)); resp.Outcome != model.OutcomeTargetError {
		t.Fatalf("scan error = %+v", resp)
	}
	mock.ExpectQuery("SELECT 1").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1).AddRow(2).RowError(1, errors.New("rows")))
	if resp := vu.Do(context.Background(), mysqlRequest("query", true)); resp.Outcome != model.OutcomeTargetError {
		t.Fatalf("rows error = %+v", resp)
	}
	if resp := vu.Do(context.Background(), mysqlRequest("bad", true)); resp.ErrorClass != "mysql_mode" {
		t.Fatalf("mode = %+v", resp)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMySQLExec(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rt, _ := mysqlRuntime(t, db)
	vu := rt.NewVU(1)
	mock.ExpectExec("SELECT 1").WillReturnResult(sqlmock.NewResult(7, 3))
	resp := vu.Do(context.Background(), mysqlRequest("exec", true))
	if resp.Outcome != model.OutcomeSuccess || !strings.Contains(string(resp.Body), "rows_affected") || !strings.Contains(string(resp.Body), "last_insert_id") {
		t.Fatalf("exec = %+v body=%s", resp, resp.Body)
	}
	mock.ExpectExec("SELECT 1").WillReturnResult(sqlmock.NewErrorResult(errors.New("result")))
	if resp := vu.Do(context.Background(), mysqlRequest("exec", true)); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("exec meta error = %+v", resp)
	}
	mock.ExpectExec("SELECT 1").WillReturnError(errors.New("exec boom"))
	if resp := vu.Do(context.Background(), mysqlRequest("exec", true)); resp.Outcome != model.OutcomeTargetError {
		t.Fatalf("exec err = %+v", resp)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMySQLCanceledContextIsNeutral(t *testing.T) {
	pool := &fakeSQLPool{query: func(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
		return nil, context.Canceled
	}}
	rt, _ := mysqlRuntime(t, pool)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	vu := rt.NewVU(1)
	resp := vu.Do(ctx, mysqlRequest("query", true))
	if resp.Outcome != model.OutcomeSuccess || resp.Err != nil {
		t.Fatalf("canceled = %+v", resp)
	}
}

func TestMySQLPoolError(t *testing.T) {
	rt, _ := newRuntime("run", testConnections(t), deps{openDB: func(exec.MySQLConfig, string) (sqlPool, error) { return nil, errors.New("open") }})
	vu := rt.NewVU(1)
	if resp := vu.Do(context.Background(), mysqlRequest("query", true)); resp.Outcome != model.OutcomeGeneratorError {
		t.Fatalf("pool = %+v", resp)
	}
	rtOK, _ := mysqlRuntime(t, &fakeSQLPool{})
	vuOK := rtOK.NewVU(1)
	req := &exec.ProtocolRequest{Kind: exec.ProtocolMySQL, Connection: "db"}
	if resp := vuOK.Do(context.Background(), req); resp.ErrorClass != "mysql_request" {
		t.Fatalf("missing sql = %+v", resp)
	}
}

func TestBuildMySQLDSN(t *testing.T) {
	dsn := buildMySQLDSN(exec.MySQLConfig{
		Host: "127.0.0.1", Port: 3307, User: "u", Password: "p", Database: "d",
		Params: map[string]string{"charset": "utf8mb4"}, TLS: "skip-verify", DialTimeout: 3 * time.Second,
	})
	for _, want := range []string{"u:p@tcp(127.0.0.1:3307)/d", "charset=utf8mb4", "tls=skip-verify", "timeout=3s", "parseTime=true"} {
		if !strings.Contains(dsn, want) {
			t.Fatalf("dsn %q missing %q", dsn, want)
		}
	}
	dsn = buildMySQLDSN(exec.MySQLConfig{Host: "h", Port: 3306, User: "u", Database: "d", TLS: "true"})
	if !strings.Contains(dsn, "tls=true") || !strings.Contains(dsn, "charset=utf8mb4") {
		t.Fatalf("dsn = %q", dsn)
	}
}
