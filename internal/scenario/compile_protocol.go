package scenario

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"crestload/internal/exec"
)

func (b *builder) compileHTTPEndpoint(def *yamlHTTPEndpoint, name, group string) Step {
	if t, err := CompileTemplate(def.Path); err == nil {
		if raw, ok := t.Static(); ok {
			if u, err := url.Parse(raw); err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
				b.hasRelativeHTTP = true
			}
		} else {
			b.hasRelativeHTTP = true
		}
	}
	st := b.compileRequest(&yamlRequest{
		Name: name, Group: group, Method: def.Method, Path: def.Path, Headers: def.Headers,
		Body: def.Body, Expect: def.Expect, Extract: def.Extract,
		TimeoutMS: def.TimeoutMS, ContinueOnError: def.ContinueOnError,
	}, 0)
	if st == nil {
		return nil
	}
	return st
}

func (b *builder) compileWebSocketEndpoint(def *yamlWebSocketEndpoint, name, group string) Step {
	st := &ProtocolStep{
		Name: name, Group: group, Kind: exec.ProtocolWebSocket,
		Timeout: b.compileTimeout(def.TimeoutMS), ContinueOnError: def.ContinueOnError,
	}
	if strings.TrimSpace(def.URL) == "" {
		b.errf(0, "endpoint %q websocket.url is required", name)
		return nil
	}
	urlTemplate, err := CompileTemplate(def.URL)
	if err != nil {
		b.errf(0, "endpoint %q websocket.url: %v", name, err)
		return nil
	}
	if raw, ok := urlTemplate.Static(); ok {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "ws" && u.Scheme != "wss") || u.Host == "" {
			b.errf(0, "endpoint %q websocket.url must be a valid ws(s) URL", name)
			return nil
		}
	}
	sendType := strings.ToLower(strings.TrimSpace(def.SendType))
	if sendType == "" {
		sendType = "text"
	}
	if sendType != "text" && sendType != "binary" {
		b.errf(0, "endpoint %q websocket.send_type must be text or binary", name)
		return nil
	}
	var send *Template
	if def.Send != "" {
		if len(def.Send) > maxRequestBody {
			b.errf(0, "endpoint %q websocket.send exceeds %d bytes", name, maxRequestBody)
			return nil
		}
		send, err = CompileTemplate(def.Send)
		if err != nil {
			b.errf(0, "endpoint %q websocket.send: %v", name, err)
			return nil
		}
	}
	expectReply := def.Expect != nil || len(def.Extract) > 0
	if send == nil && !expectReply {
		b.errf(0, "endpoint %q websocket must send a message or expect a reply", name)
		return nil
	}
	st.ExpectedStatus, st.Assertions = b.compileExpectations(def.Expect, 0, false)
	st.Extractors = b.compileExtractors(def.Extract, 0, false)
	st.WebSocket = &WebSocketStep{
		URL: urlTemplate, Headers: b.compileHeaders(def.Headers, 0, "websocket headers"),
		SendType: sendType, Send: send, Reuse: def.Reuse, ExpectReply: expectReply,
	}
	b.requests++
	return st
}

func (b *builder) compileMySQLEndpoint(def *yamlMySQLEndpoint, name string, conns *connectionSet, group string) Step {
	if !b.requireConnection(def.Connection, exec.ProtocolMySQL, name, conns) {
		return nil
	}
	mode := strings.ToLower(strings.TrimSpace(def.Mode))
	if mode == "" {
		mode = "query"
	}
	if mode != "query" && mode != "exec" {
		b.errf(0, "endpoint %q mysql.mode must be query or exec", name)
		return nil
	}
	query, ok := b.compileOperationTemplate(def.SQL, name, "mysql.sql")
	if !ok {
		return nil
	}
	args, ok := b.compileArgs(def.Args, name)
	if !ok {
		return nil
	}
	maxRows := def.MaxRows
	if maxRows == 0 {
		maxRows = 100
	}
	if maxRows < 1 || maxRows > maxMySQLRows {
		b.errf(0, "endpoint %q mysql.max_rows must be between 1 and %d", name, maxMySQLRows)
		return nil
	}
	st := &ProtocolStep{
		Name: name, Group: group, Kind: exec.ProtocolMySQL, Connection: def.Connection,
		Timeout: b.compileTimeout(def.TimeoutMS), ContinueOnError: def.ContinueOnError,
	}
	st.ExpectedStatus, st.Assertions = b.compileExpectations(def.Expect, 0, false)
	st.Extractors = b.compileExtractors(def.Extract, 0, false)
	st.SQL = &SQLStep{Mode: mode, Query: query, Args: args, MaxRows: maxRows}
	b.requests++
	return st
}

func (b *builder) compileClickHouseEndpoint(def *yamlClickHouseEndpoint, name string, conns *connectionSet, group string) Step {
	if !b.requireConnection(def.Connection, exec.ProtocolClickHouse, name, conns) {
		return nil
	}
	query, ok := b.compileOperationTemplate(def.Query, name, "clickhouse.query")
	if !ok {
		return nil
	}
	st := &ProtocolStep{
		Name: name, Group: group, Kind: exec.ProtocolClickHouse, Connection: def.Connection,
		Timeout: b.compileTimeout(def.TimeoutMS), ContinueOnError: def.ContinueOnError,
	}
	st.ExpectedStatus, st.Assertions = b.compileExpectations(def.Expect, 0, true)
	st.Extractors = b.compileExtractors(def.Extract, 0, true)
	st.SQL = &SQLStep{Mode: "query", Query: query, MaxRows: 0}
	b.requests++
	return st
}

func (b *builder) compileKafkaEndpoint(def *yamlKafkaEndpoint, name string, conns *connectionSet, group string) Step {
	if !b.requireConnection(def.Connection, exec.ProtocolKafka, name, conns) {
		return nil
	}
	action := strings.ToLower(strings.TrimSpace(def.Action))
	if action == "" {
		action = "produce"
	}
	if action != "produce" && action != "consume" {
		b.errf(0, "endpoint %q kafka.action must be produce or consume", name)
		return nil
	}
	topic, ok := b.compileOperationTemplate(def.Topic, name, "kafka.topic")
	if !ok {
		return nil
	}
	if action == "consume" {
		if _, static := topic.Static(); !static {
			b.errf(0, "endpoint %q kafka.topic must be a static string when action is consume", name)
			return nil
		}
	}
	st := &ProtocolStep{
		Name: name, Group: group, Kind: exec.ProtocolKafka, Connection: def.Connection,
		Timeout: b.compileTimeout(def.TimeoutMS), ContinueOnError: def.ContinueOnError,
	}
	st.ExpectedStatus, st.Assertions = b.compileExpectations(def.Expect, 0, false)
	st.Extractors = b.compileExtractors(def.Extract, 0, true)
	step := &KafkaStep{Action: action, Topic: topic, Headers: b.compileHeaders(def.Headers, 0, "kafka headers")}
	if action == "produce" {
		var ok bool
		if step.Value, ok = b.compileOptionalTemplate(def.Value, maxRequestBody, name, "kafka.value"); !ok {
			return nil
		}
		if step.Key, ok = b.compileOptionalTemplate(def.Key, maxRequestBody, name, "kafka.key"); !ok {
			return nil
		}
		if def.Group != "" || def.Start != "" || def.MaxRecords != 0 || def.MinRecords != 0 {
			b.errf(0, "endpoint %q kafka consume fields are not valid when action is produce", name)
			return nil
		}
	} else {
		if def.Value != "" || def.Key != "" || len(def.Headers) > 0 {
			b.errf(0, "endpoint %q kafka produce fields are not valid when action is consume", name)
			return nil
		}
		if len(def.Group) > 200 {
			b.errf(0, "endpoint %q kafka.group is too long (max 200)", name)
			return nil
		}
		step.Group = def.Group
		step.Start = strings.ToLower(strings.TrimSpace(def.Start))
		if step.Start == "" {
			step.Start = "latest"
		}
		if step.Start != "latest" && step.Start != "earliest" {
			b.errf(0, "endpoint %q kafka.start must be latest or earliest", name)
			return nil
		}
		step.MaxRecords = def.MaxRecords
		if step.MaxRecords == 0 {
			step.MaxRecords = 1
		}
		if step.MaxRecords < 1 || step.MaxRecords > maxKafkaRecords {
			b.errf(0, "endpoint %q kafka.max_records must be between 1 and %d", name, maxKafkaRecords)
			return nil
		}
		step.MinRecords = def.MinRecords
		if step.MinRecords < 0 || step.MinRecords > step.MaxRecords {
			b.errf(0, "endpoint %q kafka.min_records must satisfy 0 <= min_records <= max_records", name)
			return nil
		}
	}
	st.Kafka = step
	b.requests++
	return st
}

func (b *builder) requireConnection(name string, kind exec.ProtocolKind, endpoint string, conns *connectionSet) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		b.errf(0, "endpoint %q connection is required", endpoint)
		return false
	}
	conn := conns.byName[name]
	if conn == nil {
		b.errf(0, "endpoint %q references unknown connection %q", endpoint, name)
		return false
	}
	if conn.Kind != kind {
		b.errf(0, "endpoint %q requires a %s connection, but %q is %s", endpoint, kind, name, conn.Kind)
		return false
	}
	conns.used[name] = true
	return true
}

func (b *builder) compileOperationTemplate(raw, endpoint, field string) (*Template, bool) {
	if strings.TrimSpace(raw) == "" {
		b.errf(0, "endpoint %q %s is required", endpoint, field)
		return nil, false
	}
	if len(raw) > maxRequestBody {
		b.errf(0, "endpoint %q %s exceeds %d bytes", endpoint, field, maxRequestBody)
		return nil, false
	}
	t, err := CompileTemplate(raw)
	if err != nil {
		b.errf(0, "endpoint %q %s: %v", endpoint, field, err)
		return nil, false
	}
	return t, true
}

func (b *builder) compileOptionalTemplate(raw string, limit int, endpoint, field string) (*Template, bool) {
	if raw == "" {
		return nil, true
	}
	if len(raw) > limit {
		b.errf(0, "endpoint %q %s exceeds %d bytes", endpoint, field, limit)
		return nil, false
	}
	t, err := CompileTemplate(raw)
	if err != nil {
		b.errf(0, "endpoint %q %s: %v", endpoint, field, err)
		return nil, false
	}
	return t, true
}

func (b *builder) compileArgs(args []string, endpoint string) ([]*Template, bool) {
	if len(args) > maxArgs {
		b.errf(0, "endpoint %q mysql.args exceeds %d entries", endpoint, maxArgs)
		return nil, false
	}
	out := make([]*Template, 0, len(args))
	for i, raw := range args {
		if len(raw) > maxRequestBody {
			b.errf(0, "endpoint %q mysql.args[%d] is too large", endpoint, i)
			return nil, false
		}
		t, err := CompileTemplate(raw)
		if err != nil {
			b.errf(0, "endpoint %q mysql.args[%d]: %v", endpoint, i, err)
			return nil, false
		}
		out = append(out, t)
	}
	return out, true
}

func (b *builder) compileTimeout(ms int) time.Duration {
	if ms == 0 {
		return 0
	}
	if ms < 100 || ms > 300000 {
		b.errf(0, "timeout_ms must be between 100 and 300000")
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

// compileGRPCEndpoint compiles one unary gRPC call.
func (b *builder) compileGRPCEndpoint(def *yamlGRPCEndpoint, name string, conns *connectionSet, group string) Step {
	if !b.requireConnection(def.Connection, exec.ProtocolGRPC, name, conns) {
		return nil
	}
	method := strings.TrimSpace(def.Method)
	if method == "" {
		b.errf(0, "endpoint %q grpc.method is required (format /package.Service/Method)", name)
		return nil
	}
	if !strings.HasPrefix(method, "/") {
		method = "/" + method
	}
	if strings.Count(method, "/") != 2 || strings.TrimPrefix(method, "/") == "" {
		b.errf(0, "endpoint %q grpc.method must be /package.Service/Method", name)
		return nil
	}
	if len(method) > 300 {
		b.errf(0, "endpoint %q grpc.method is too long (max 300)", name)
		return nil
	}
	step := &ProtocolStep{
		Name: name, Group: group, Kind: exec.ProtocolGRPC, Connection: def.Connection,
		Timeout: b.compileTimeout(def.TimeoutMS), ContinueOnError: def.ContinueOnError,
	}
	grpcStep := &GRPCStep{Method: method}
	if strings.TrimSpace(def.Body) != "" {
		body, ok := b.compileOptionalTemplate(def.Body, maxRequestBody, name, "grpc.body")
		if !ok {
			return nil
		}
		grpcStep.Body = body
	}
	metadata := b.compileHeaders(def.Metadata, 0, "grpc metadata")
	grpcStep.Metadata = metadata
	step.GRPC = grpcStep
	step.ExpectedStatus, step.Assertions = b.compileExpectations(def.Expect, 0, false)
	step.Extractors = b.compileExtractors(def.Extract, 0, true)
	b.requests++
	return step
}

// compilePostgresEndpoint compiles one PostgreSQL query or exec.
func (b *builder) compilePostgresEndpoint(def *yamlPostgresEndpoint, name string, conns *connectionSet, group string) Step {
	if !b.requireConnection(def.Connection, exec.ProtocolPostgres, name, conns) {
		return nil
	}
	mode := strings.ToLower(strings.TrimSpace(def.Mode))
	if mode == "" {
		mode = "query"
	}
	if mode != "query" && mode != "exec" {
		b.errf(0, "endpoint %q postgres.mode must be query or exec", name)
		return nil
	}
	if strings.TrimSpace(def.SQL) == "" {
		b.errf(0, "endpoint %q postgres.sql is required", name)
		return nil
	}
	query, ok := b.compileOperationTemplate(def.SQL, name, "postgres.sql")
	if !ok {
		return nil
	}
	if len(def.Args) > maxArgs {
		b.errf(0, "endpoint %q postgres.args exceeds %d entries", name, maxArgs)
		return nil
	}
	args := make([]*Template, 0, len(def.Args))
	for i, arg := range def.Args {
		t, ok := b.compileOperationTemplate(arg, name, fmt.Sprintf("postgres.args[%d]", i))
		if !ok {
			return nil
		}
		args = append(args, t)
	}
	maxRows := def.MaxRows
	if maxRows == 0 {
		maxRows = 100
	}
	if maxRows < 1 || maxRows > maxMySQLRows {
		b.errf(0, "endpoint %q postgres.max_rows must be between 1 and %d", name, maxMySQLRows)
		return nil
	}
	st := &ProtocolStep{
		Name: name, Group: group, Kind: exec.ProtocolPostgres, Connection: def.Connection,
		Timeout: b.compileTimeout(def.TimeoutMS), ContinueOnError: def.ContinueOnError,
	}
	st.ExpectedStatus, st.Assertions = b.compileExpectations(def.Expect, 0, false)
	st.Extractors = b.compileExtractors(def.Extract, 0, true)
	st.SQL = &SQLStep{Mode: mode, Query: query, Args: args, MaxRows: maxRows}
	b.requests++
	return st
}

// compileRedisEndpoint compiles one Redis command.
func (b *builder) compileRedisEndpoint(def *yamlRedisEndpoint, name string, conns *connectionSet, group string) Step {
	if !b.requireConnection(def.Connection, exec.ProtocolRedis, name, conns) {
		return nil
	}
	command := strings.ToUpper(strings.TrimSpace(def.Command))
	if command == "" {
		b.errf(0, "endpoint %q redis.command is required", name)
		return nil
	}
	if len(command) > 64 {
		b.errf(0, "endpoint %q redis.command is too long (max 64)", name)
		return nil
	}
	if len(def.Args) > maxArgs {
		b.errf(0, "endpoint %q redis.args has too many entries (max %d)", name, maxArgs)
		return nil
	}
	args := make([]*Template, 0, len(def.Args))
	for i, arg := range def.Args {
		t, ok := b.compileOperationTemplate(arg, name, fmt.Sprintf("redis.args[%d]", i))
		if !ok {
			return nil
		}
		args = append(args, t)
	}
	st := &ProtocolStep{
		Name: name, Group: group, Kind: exec.ProtocolRedis, Connection: def.Connection,
		Timeout: b.compileTimeout(def.TimeoutMS), ContinueOnError: def.ContinueOnError,
	}
	st.ExpectedStatus, st.Assertions = b.compileExpectations(def.Expect, 0, false)
	st.Extractors = b.compileExtractors(def.Extract, 0, true)
	st.Redis = &RedisStep{Command: command, Args: args}
	b.requests++
	return st
}
