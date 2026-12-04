package proto

import (
	"context"

	"crestload/internal/exec"
)

func (v *VU) doSql(ctx context.Context, req *exec.ProtocolRequest) *exec.HTTPResponse {
	conn, err := v.rt.connection(req.Connection)
	if err != nil {
		return generatorFailed("connection_missing", err)
	}
	switch conn.Kind {
	case exec.ProtocolMySQL:
		return v.doMySQL(ctx, req, conn)
	case exec.ProtocolClickHouse:
		return v.doClickHouse(ctx, req, conn)
	case exec.ProtocolPostgres:
		return v.doPostgres(ctx, req, conn)
	case exec.ProtocolRedis:
		return v.doRedis(ctx, req)
	default:
		return generatorFailed("connection_kind", errUnsupportedConnection(conn.Kind))
	}
}
