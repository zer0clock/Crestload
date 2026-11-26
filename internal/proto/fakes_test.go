package proto

import (
	"context"
	"database/sql"
	"sync"
	"time"
)

type fakeSQLPool struct {
	mu     sync.Mutex
	closed int
	query  func(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	exec   func(ctx context.Context, q string, args ...any) (sql.Result, error)
}

func (p *fakeSQLPool) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	if p.query != nil {
		return p.query(ctx, q, args...)
	}
	return nil, nil
}

func (p *fakeSQLPool) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	if p.exec != nil {
		return p.exec(ctx, q, args...)
	}
	return sql.Result(nil), nil
}

func (p *fakeSQLPool) Close() error                     { p.mu.Lock(); p.closed++; p.mu.Unlock(); return nil }
func (p *fakeSQLPool) SetMaxOpenConns(int)              {}
func (p *fakeSQLPool) SetMaxIdleConns(int)              {}
func (p *fakeSQLPool) SetConnMaxLifetime(time.Duration) {}

type fakeKafkaProducer struct {
	mu      sync.Mutex
	produce func(ctx context.Context, rec kafkaRecord) (int32, int64, error)
	closed  int
	calls   int
}

func (p *fakeKafkaProducer) Produce(ctx context.Context, rec kafkaRecord) (int32, int64, error) {
	p.mu.Lock()
	p.calls++
	p.mu.Unlock()
	if p.produce != nil {
		return p.produce(ctx, rec)
	}
	return 1, 2, nil
}
func (p *fakeKafkaProducer) Close() { p.mu.Lock(); p.closed++; p.mu.Unlock() }

type fakeKafkaConsumer struct {
	mu     sync.Mutex
	poll   func(ctx context.Context, max int) ([]kafkaRecord, error)
	closed int
	calls  int
}

func (c *fakeKafkaConsumer) Poll(ctx context.Context, max int) ([]kafkaRecord, error) {
	c.mu.Lock()
	c.calls++
	c.mu.Unlock()
	if c.poll != nil {
		return c.poll(ctx, max)
	}
	return nil, nil
}
func (c *fakeKafkaConsumer) Close() { c.mu.Lock(); c.closed++; c.mu.Unlock() }
