package proto

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/dynamicpb"

	"crestload/internal/exec"
	"crestload/internal/model"
)

// doGRPC executes one unary call and renders the response as protojson.
func (v *VU) doGRPC(ctx context.Context, req *exec.ProtocolRequest) *exec.HTTPResponse {
	op := req.GRPC
	if op == nil {
		return generatorFailed("protocol_request", fmt.Errorf("missing grpc request"))
	}
	conn, err := v.rt.connection(req.Connection)
	if err != nil {
		return generatorFailed("protocol_connection", err)
	}
	client, err := v.rt.grpcClient(conn)
	if err != nil {
		return generatorFailed("protocol_connection", err)
	}
	desc, err := client.methodDescriptor(ctx, op.Method)
	if err != nil {
		return generatorFailed("grpc_descriptor", err)
	}
	input := dynamicpb.NewMessage(desc.Input())
	if len(op.Body) > 0 {
		if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(op.Body, input); err != nil {
			return generatorFailed("grpc_request", fmt.Errorf("grpc body: %w", err))
		}
	}
	started := time.Now()
	callCtx := ctx
	if op.Metadata != nil {
		callCtx = metadata.NewOutgoingContext(ctx, metadata.New(op.Metadata))
	}
	output := dynamicpb.NewMessage(desc.Output())
	var header metadata.MD
	err = client.conn.Invoke(callCtx, op.Method, input, output, grpc.Header(&header))
	elapsed := max(time.Since(started), time.Nanosecond)
	if err != nil {
		code := status.Code(err)
		res := failed("grpc_"+camelToSnake(code.String()), err)
		if code == codes.DeadlineExceeded {
			res.ErrorClass = "grpc_timeout"
		}
		res.Elapsed = elapsed
		res.Status = int(code)
		res.Header = metadataHeader(header)
		return res
	}
	body, err := renderGRPCResponseHook(output)
	if err != nil {
		return generatorFailed("grpc_response", err)
	}
	return &exec.HTTPResponse{
		Status:   int(codes.OK),
		Body:     body,
		BytesIn:  int64(len(body)),
		BytesOut: int64(len(op.Body)),
		Elapsed:  elapsed,
		Header:   metadataHeader(header),
		Outcome:  model.OutcomeSuccess,
	}
}

// renderGRPCResponseHook is a seam so tests can exercise marshal failures.
var renderGRPCResponseHook = renderGRPCResponse

// renderGRPCResponse marshals a dynamic response message as protojson.
func renderGRPCResponse(message *dynamicpb.Message) ([]byte, error) {
	body, err := protojson.MarshalOptions{}.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf("grpc response marshal: %w", err)
	}
	return body, nil
}

func metadataHeader(md metadata.MD) http.Header {
	if len(md) == 0 {
		return nil
	}
	keys := make([]string, 0, len(md))
	for key := range md {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	header := make(http.Header, len(md))
	for _, key := range keys {
		values := md[key]
		if len(values) == 0 {
			continue
		}
		header.Set(key, strings.Join(values, ","))
	}
	if len(header) == 0 {
		return nil
	}
	return header
}
