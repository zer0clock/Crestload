package scenario

import "testing"

func TestParseGroupsV1(t *testing.T) {
	source := `version: 1
defaults:
  base_url: "http://127.0.0.1:1"
flows:
  - name: plain
    steps:
      - request: {path: /x, group: api}
  - name: with-tx
    steps:
      - transaction:
          name: checkout
          group: tx-group
          steps:
            - request: {path: /y}
`
	scn, err := Parse([]byte(source))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	requestStep, ok := scn.Flows[0].Steps[0].(*RequestStep)
	if !ok || requestStep.Group != "api" {
		t.Fatalf("request group = %+v", scn.Flows[0].Steps[0])
	}
	txStep, ok := scn.Flows[1].Steps[0].(*TransactionStep)
	if !ok || txStep.Group != "tx-group" {
		t.Fatalf("transaction group = %+v", scn.Flows[1].Steps[0])
	}
}

func TestParseGroupsV2(t *testing.T) {
	source := `version: 2
defaults:
  base_url: "http://127.0.0.1:1"
endpoints:
  - name: health
    protocol: http
    group: api
    http: {path: /healthz}
  - name: plain
    protocol: http
    http: {path: /plain}
  - name: kafka-out
    protocol: kafka
    group: stream
    kafka: {connection: k, action: produce, topic: t}
connections:
  - name: k
    kind: kafka
    kafka: {brokers: ["127.0.0.1:9092"]}
transactions:
  - name: browse
    group: tx
    steps:
      - endpoint: health
      - endpoint: kafka-out
`
	scn, err := Parse([]byte(source))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	var httpStep *RequestStep
	var kafkaStep *ProtocolStep
	var walk func(steps []Step)
	walk = func(steps []Step) {
		for _, step := range steps {
			switch s := step.(type) {
			case *RequestStep:
				if s.Name == "health" {
					httpStep = s
				}
			case *ProtocolStep:
				if s.Name == "kafka-out" {
					kafkaStep = s
				}
			case *TransactionStep:
				walk(s.Steps)
			}
		}
	}
	for _, flow := range scn.Flows {
		walk(flow.Steps)
	}
	if httpStep == nil || httpStep.Group != "api" {
		t.Fatalf("http endpoint group = %+v", httpStep)
	}
	if kafkaStep == nil || kafkaStep.Group != "stream" {
		t.Fatalf("kafka endpoint group = %+v", kafkaStep)
	}
	var txStep *TransactionStep
	for _, flow := range scn.Flows {
		for _, step := range flow.Steps {
			if tx, ok := step.(*TransactionStep); ok {
				txStep = tx
			}
		}
	}
	if txStep == nil || txStep.Group != "tx" {
		t.Fatalf("v2 transaction group = %+v", txStep)
	}
}
