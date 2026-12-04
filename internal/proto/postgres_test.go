package proto

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func postgresTestRT(t *testing.T, d deps) *Runtime {
	t.Helper()
	if d.openPostgres == nil {
		d.openPostgres = func(exec.PostgresConfig, string) (sqlPool, error) { return &fakeSQLPool{}, nil }
	}
	rt, err := newRuntime("run", map[string]exec.Connection{
		"pg": {Name: "pg", Kind: exec.ProtocolPostgres, Postgres: &exec.PostgresConfig{
			Host: "127.0.0.1", Port: 5432, User: "u", Database: "d", MaxOpen: 2, MaxIdle: 1,
		}},
	}, d)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	return rt
}

func TestBuildPostgresDSN(t *testing.T) {
	dsn := buildPostgresDSN(exec.PostgresConfig{
		Host: "db.internal", Port: 5433, User: "app", Password: "p@ss word", Database: "load test",
		SSLMode: "require", DialTimeout: 3 * time.Second, Params: map[string]string{"search_path": "public"},
	})
	for _, want := range []string{"postgres://", "app:", "db.internal:5433", "sslmode=require", "search_path=public", "connect_timeout=3", "application_name=crestload"} {
		if !strings.Contains(dsn, want) {
			t.Fatalf("dsn %q missing %q", dsn, want)
		}
	}
	if strings.Contains(dsn, "p@ss word") {
		t.Fatalf("password not escaped: %q", dsn)
	}
	plain := buildPostgresDSN(exec.PostgresConfig{Host: "h", Port: 1, User: "u", Database: "d"})
	if !strings.Contains(plain, "sslmode=disable") {
		t.Fatalf("default sslmode: %q", plain)
	}
}

func TestOpenPostgresPool(t *testing.T) {
	pool, err := openPostgresPool(exec.PostgresConfig{}, "postgres://u:p@127.0.0.1:5432/d?sslmode=disable")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	_ = pool.Close()
	if pool, err := openPostgresPool(exec.PostgresConfig{}, "postgres://%zz"); err == nil && pool != nil {
		_ = pool.Close()
	}
}

func TestPostgresQueryAndExec(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	rt := postgresTestRT(t, deps{openPostgres: func(exec.PostgresConfig, string) (sqlPool, error) { return db, nil }})
	rows := sqlmock.NewRows([]string{"id", "name"}).AddRow(1, "alpha").AddRow(2, []byte("beta"))
	mock.ExpectQuery("SELECT").WillReturnRows(rows)
	vu := rt.NewVU(1)
	resp := vu.Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolPostgres, Connection: "pg", Capture: true,
		SQL: &exec.SQLRequest{Mode: "query", Query: "SELECT id, name FROM t", MaxRows: 10},
	})
	if resp.Outcome != model.OutcomeSuccess || !strings.Contains(string(resp.Body), "alpha") {
		t.Fatalf("query response = %+v body=%s", resp, resp.Body)
	}
	mock.ExpectExec("UPDATE").WillReturnResult(sqlmock.NewResult(7, 2))
	execResp := vu.Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolPostgres, Connection: "pg", Capture: true,
		SQL: &exec.SQLRequest{Mode: "exec", Query: "UPDATE t SET x = 1"},
	})
	if execResp.Outcome != model.OutcomeSuccess || !strings.Contains(string(execResp.Body), "rows_affected") {
		t.Fatalf("exec response = %+v body=%s", execResp, execResp.Body)
	}
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	uncaptured := vu.Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolPostgres, Connection: "pg", SQL: &exec.SQLRequest{Mode: "query", Query: "SELECT id FROM t"},
	})
	if uncaptured.Outcome != model.OutcomeSuccess || len(uncaptured.Body) != 0 {
		t.Fatalf("uncaptured response = %+v", uncaptured)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

func TestPostgresErrors(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	rt := postgresTestRT(t, deps{openPostgres: func(exec.PostgresConfig, string) (sqlPool, error) { return db, nil }})
	vu := rt.NewVU(1)
	mock.ExpectQuery("SELECT").WillReturnError(errors.New("boom"))
	resp := vu.Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolPostgres, Connection: "pg", SQL: &exec.SQLRequest{Mode: "query", Query: "SELECT 1"},
	})
	if resp.Outcome != model.OutcomeTargetError || !strings.HasPrefix(resp.ErrorClass, "postgres_query") {
		t.Fatalf("query error = %+v", resp)
	}
	mock.ExpectExec("DELETE").WillReturnError(errors.New("boom"))
	resp = vu.Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolPostgres, Connection: "pg", SQL: &exec.SQLRequest{Mode: "exec", Query: "DELETE FROM t"},
	})
	if resp.Outcome != model.OutcomeTargetError || !strings.HasPrefix(resp.ErrorClass, "postgres_exec") {
		t.Fatalf("exec error = %+v", resp)
	}
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1).RowError(0, errors.New("rows")))
	resp = vu.Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolPostgres, Connection: "pg", Capture: true, SQL: &exec.SQLRequest{Mode: "query", Query: "SELECT id FROM t"},
	})
	if resp.Outcome != model.OutcomeTargetError {
		t.Fatalf("rows error = %+v", resp)
	}
	missing := vu.Do(context.Background(), &exec.ProtocolRequest{Kind: exec.ProtocolPostgres, Connection: "pg"})
	if missing.ErrorClass != "postgres_request" {
		t.Fatalf("missing request = %+v", missing)
	}
	badMode := vu.Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolPostgres, Connection: "pg", SQL: &exec.SQLRequest{Mode: "wat", Query: "SELECT 1"},
	})
	if badMode.ErrorClass != "postgres_mode" {
		t.Fatalf("bad mode = %+v", badMode)
	}
	columnsDB, columnsMock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer columnsDB.Close()
	columnsRT := postgresTestRT(t, deps{
		openPostgres: func(exec.PostgresConfig, string) (sqlPool, error) { return columnsDB, nil },
		columns:      func(*sql.Rows) ([]string, error) { return nil, errors.New("columns") },
	})
	columnsMock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	if resp := columnsRT.NewVU(2).Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolPostgres, Connection: "pg", Capture: true, SQL: &exec.SQLRequest{Mode: "query", Query: "SELECT id FROM t"},
	}); resp.Outcome != model.OutcomeTargetError {
		t.Fatalf("columns error = %+v", resp)
	}
	scanDB, scanMock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer scanDB.Close()
	scanRT := postgresTestRT(t, deps{
		openPostgres: func(exec.PostgresConfig, string) (sqlPool, error) { return scanDB, nil },
		scan:         func(*sql.Rows, ...any) error { return errors.New("scan") },
	})
	scanMock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	if resp := scanRT.NewVU(3).Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolPostgres, Connection: "pg", Capture: true, SQL: &exec.SQLRequest{Mode: "query", Query: "SELECT id FROM t"},
	}); resp.Outcome != model.OutcomeTargetError {
		t.Fatalf("scan error = %+v", resp)
	}
	pool := &fakeSQLPool{query: func(context.Context, string, ...any) (*sql.Rows, error) { return nil, context.Canceled }}
	cancelRT := postgresTestRT(t, deps{openPostgres: func(exec.PostgresConfig, string) (sqlPool, error) { return pool, nil }})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if resp := cancelRT.NewVU(3).Do(ctx, &exec.ProtocolRequest{
		Kind: exec.ProtocolPostgres, Connection: "pg", SQL: &exec.SQLRequest{Mode: "query", Query: "SELECT 1"},
	}); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("canceled postgres = %+v", resp)
	}
}

func TestPostgresRuntimeClose(t *testing.T) {
	pool := &fakeSQLPool{}
	rt := postgresTestRT(t, deps{openPostgres: func(exec.PostgresConfig, string) (sqlPool, error) { return pool, nil }})
	conn, err := rt.connection("pg")
	if err != nil {
		t.Fatalf("connection: %v", err)
	}
	if _, err := rt.postgresPool(conn); err != nil {
		t.Fatalf("pool: %v", err)
	}
	rt.Close()
	if pool.closed == 0 {
		t.Fatal("postgres pool not closed")
	}
}

func TestPostgresPoolErrors(t *testing.T) {
	rt := postgresTestRT(t, deps{openPostgres: func(exec.PostgresConfig, string) (sqlPool, error) {
		return nil, errors.New("pool boom")
	}})
	resp := rt.NewVU(1).Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolPostgres, Connection: "pg", SQL: &exec.SQLRequest{Mode: "query", Query: "SELECT 1"},
	})
	if resp.ErrorClass != "postgres_pool" {
		t.Fatalf("pool error = %+v", resp)
	}
	if _, err := rt.postgresPool(exec.Connection{Name: "x", Kind: exec.ProtocolPostgres}); err == nil {
		t.Fatal("kind mismatch accepted")
	}
	rt.Close()
	if _, err := rt.postgresPool(exec.Connection{Name: "pg", Kind: exec.ProtocolPostgres, Postgres: &exec.PostgresConfig{}}); err == nil {
		t.Fatal("closed runtime accepted")
	}
}

func TestPostgresTruncatedRows(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	rt := postgresTestRT(t, deps{openPostgres: func(exec.PostgresConfig, string) (sqlPool, error) { return db, nil }})
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1).AddRow(2))
	resp := rt.NewVU(1).Do(context.Background(), &exec.ProtocolRequest{
		Kind: exec.ProtocolPostgres, Connection: "pg", Capture: true,
		SQL: &exec.SQLRequest{Mode: "query", Query: "SELECT id FROM t", MaxRows: 1},
	})
	if resp.Outcome != model.OutcomeSuccess || !strings.Contains(string(resp.Body), `"truncated":true`) {
		t.Fatalf("truncated response = %+v body=%s", resp, resp.Body)
	}
}
