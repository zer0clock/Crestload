package scenario

import (
	"sort"
	"strings"
	"time"
)

const (
	maxConnections  = 100
	maxEndpoints    = 1000
	maxTransactions = 1000
	maxArgs         = 100
	maxMySQLRows    = 10000
	maxKafkaRecords = 1000
	maxBrokers      = 20
)

// compileV2 compiles connections + endpoints + weighted transactions.
func (b *builder) compileV2(scn *Scenario, doc *yamlScenario) {
	if len(doc.Flows) > 0 {
		b.errf(0, "version 2 uses transactions, not flows")
	}
	if len(doc.Connections) > maxConnections {
		b.errf(0, "too many connections (max %d)", maxConnections)
	}
	conns := b.compileConnections(doc.Connections)
	scn.Connections = conns.defs
	if len(doc.Endpoints) == 0 {
		b.errf(0, "at least one endpoint is required")
	}
	if len(doc.Endpoints) > maxEndpoints {
		b.errf(0, "too many endpoints (max %d)", maxEndpoints)
	} else {
		endpoints, order := b.compileEndpoints(doc.Endpoints, conns)
		if len(doc.Transactions) == 0 {
			b.errf(0, "at least one transaction is required")
		}
		if len(doc.Transactions) > maxTransactions {
			b.errf(0, "too many transactions (max %d)", maxTransactions)
		} else {
			used := make(map[string]bool, len(endpoints))
			b.compileTransactions(scn, doc.Transactions, endpoints, used)
			for _, name := range order {
				if !used[name] {
					b.warnf("endpoint %q is not referenced by any transaction", name)
				}
			}
		}
	}
	scn.RequiresBaseURL = b.hasRelativeHTTP
	b.warnUnusedConnections(conns)
}

func (b *builder) warnUnusedConnections(conns *connectionSet) {
	names := make([]string, 0, len(conns.byName))
	for name := range conns.byName {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !conns.used[name] {
			b.warnf("connection %q is not referenced by any endpoint", name)
		}
	}
}

func (b *builder) compileEndpoints(defs []*yamlEndpoint, conns *connectionSet) (map[string]Step, []string) {
	out := make(map[string]Step, len(defs))
	order := make([]string, 0, len(defs))
	for i, ye := range defs {
		if ye == nil {
			b.errf(0, "endpoints[%d] is empty", i)
			continue
		}
		name := strings.TrimSpace(ye.Name)
		if name == "" {
			b.errf(0, "endpoints[%d].name is required", i)
			continue
		}
		if len(name) > 200 {
			b.errf(0, "endpoint %q name is too long (max 200)", name)
		}
		if _, exists := out[name]; exists {
			b.errf(0, "duplicate endpoint %q", name)
			continue
		}
		st := b.compileEndpoint(ye, i, name, conns)
		if st == nil {
			continue
		}
		out[name] = st
		order = append(order, name)
		b.endpoints++
	}
	return out, order
}

func (b *builder) compileEndpoint(ye *yamlEndpoint, index int, name string, conns *connectionSet) Step {
	blocks := 0
	if ye.HTTP != nil {
		blocks++
	}
	if ye.WebSocket != nil {
		blocks++
	}
	if ye.MySQL != nil {
		blocks++
	}
	if ye.ClickHouse != nil {
		blocks++
	}
	if ye.Kafka != nil {
		blocks++
	}
	if ye.GRPC != nil {
		blocks++
	}
	if ye.Postgres != nil {
		blocks++
	}
	if ye.Redis != nil {
		blocks++
	}
	if ye.MQTT != nil {
		blocks++
	}
	if ye.RocketMQ != nil {
		blocks++
	}
	if blocks != 1 {
		b.errf(0, "endpoints[%d] must contain exactly one protocol block", index)
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(ye.Protocol)) {
	case "http":
		if ye.HTTP == nil {
			b.errf(0, "endpoints[%d] protocol is http but http block is missing", index)
			return nil
		}
		return b.compileHTTPEndpoint(ye.HTTP, name, strings.TrimSpace(ye.Group))
	case "websocket":
		if ye.WebSocket == nil {
			b.errf(0, "endpoints[%d] protocol is websocket but websocket block is missing", index)
			return nil
		}
		return b.compileWebSocketEndpoint(ye.WebSocket, name, strings.TrimSpace(ye.Group))
	case "mysql":
		if ye.MySQL == nil {
			b.errf(0, "endpoints[%d] protocol is mysql but mysql block is missing", index)
			return nil
		}
		return b.compileMySQLEndpoint(ye.MySQL, name, conns, strings.TrimSpace(ye.Group))
	case "clickhouse":
		if ye.ClickHouse == nil {
			b.errf(0, "endpoints[%d] protocol is clickhouse but clickhouse block is missing", index)
			return nil
		}
		return b.compileClickHouseEndpoint(ye.ClickHouse, name, conns, strings.TrimSpace(ye.Group))
	case "kafka":
		if ye.Kafka == nil {
			b.errf(0, "endpoints[%d] protocol is kafka but kafka block is missing", index)
			return nil
		}
		return b.compileKafkaEndpoint(ye.Kafka, name, conns, strings.TrimSpace(ye.Group))
	case "grpc":
		if ye.GRPC == nil {
			b.errf(0, "endpoints[%d] protocol is grpc but grpc block is missing", index)
			return nil
		}
		return b.compileGRPCEndpoint(ye.GRPC, name, conns, strings.TrimSpace(ye.Group))
	case "postgres":
		if ye.Postgres == nil {
			b.errf(0, "endpoints[%d] protocol is postgres but postgres block is missing", index)
			return nil
		}
		return b.compilePostgresEndpoint(ye.Postgres, name, conns, strings.TrimSpace(ye.Group))
	case "redis":
		if ye.Redis == nil {
			b.errf(0, "endpoints[%d] protocol is redis but redis block is missing", index)
			return nil
		}
		return b.compileRedisEndpoint(ye.Redis, name, conns, strings.TrimSpace(ye.Group))
	case "mqtt":
		if ye.MQTT == nil {
			b.errf(0, "endpoints[%d] protocol is mqtt but mqtt block is missing", index)
			return nil
		}
		return b.compileMQTTEndpoint(ye.MQTT, name, conns, strings.TrimSpace(ye.Group))
	case "rocketmq":
		if ye.RocketMQ == nil {
			b.errf(0, "endpoints[%d] protocol is rocketmq but rocketmq block is missing", index)
			return nil
		}
		return b.compileRocketMQEndpoint(ye.RocketMQ, name, conns, strings.TrimSpace(ye.Group))
	default:
		b.errf(0, "endpoints[%d] has unsupported protocol %q", index, ye.Protocol)
		return nil
	}
}

func (b *builder) compileTransactions(scn *Scenario, defs []*yamlTransactionDef, endpoints map[string]Step, used map[string]bool) {
	names := make(map[string]bool, len(defs))
	for i, td := range defs {
		if td == nil {
			b.errf(0, "transactions[%d] is empty", i)
			continue
		}
		name := strings.TrimSpace(td.Name)
		if name == "" {
			b.errf(0, "transactions[%d].name is required", i)
			continue
		}
		if len(name) > 120 {
			b.errf(0, "transaction %q name is too long (max 120)", name)
		}
		if names[name] {
			b.errf(0, "duplicate transaction %q", name)
			continue
		}
		names[name] = true
		weight := td.Weight
		if weight <= 0 {
			weight = 1
		}
		if weight > 1000000 {
			b.errf(0, "transaction %q weight is too large", name)
			continue
		}
		wait := b.compileWait(td.WaitMS, 0, "transaction "+name)
		steps := b.compileV2Steps(td.Steps, endpoints, used)
		if len(steps) == 0 {
			b.errf(0, "transaction %q must have at least one step", name)
			continue
		}
		tx := &TransactionStep{Name: name, Group: strings.TrimSpace(td.Group), ContinueOnError: td.ContinueOnError, Steps: steps}
		scn.Flows = append(scn.Flows, &Flow{Name: name, Weight: weight, Wait: wait, Steps: []Step{tx}})
		b.transactions++
	}
}

func (b *builder) compileV2Steps(steps []*yamlStep, endpoints map[string]Step, used map[string]bool) []Step {
	if len(steps) > maxStepsPerFlow {
		b.errf(0, "transaction has too many steps (max %d)", maxStepsPerFlow)
		return nil
	}
	out := make([]Step, 0, len(steps))
	for _, ys := range steps {
		if ys == nil {
			continue
		}
		switch {
		case ys.hasEndpoint:
			name := strings.TrimSpace(ys.Endpoint)
			st := endpoints[name]
			if st == nil {
				b.errf(ys.Line, "unknown endpoint %q", name)
				continue
			}
			used[name] = true
			out = append(out, st)
		case ys.Sleep != nil:
			out = append(out, b.compileSleep(ys.Sleep, ys.Line))
		case ys.Set != nil:
			if st := b.compileSet(ys.Set, ys.Line); st != nil {
				out = append(out, st)
			}
		case ys.Request != nil || ys.Transaction != nil:
			b.errf(ys.Line, "version 2 transaction steps must reference endpoints; request/transaction are v1 steps")
		default:
			b.errf(ys.Line, "unknown transaction step")
		}
	}
	return out
}

func (b *builder) compileWait(yw *yamlWait, line int, owner string) Wait {
	if yw == nil {
		return Wait{}
	}
	min, max := yw.MinMS, yw.MaxMS
	if min < 0 || max < min || max > 600000 {
		b.errf(line, "%s wait_ms must satisfy 0 <= min_ms <= max_ms <= 600000", owner)
		return Wait{}
	}
	return Wait{Min: time.Duration(min) * time.Millisecond, Max: time.Duration(max) * time.Millisecond}
}
