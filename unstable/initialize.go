package unstable

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/BrokkAi/acp-go"
	"github.com/BrokkAi/acp-go/internal/rpcctl"
	schema "github.com/BrokkAi/acp-go/schema/unstable"
)

// Initialize negotiates ACP v1 exactly as acp.Connection.InitializeWithInfo
// does, with the unstable schema: it sends the unstable client capabilities,
// whose unstable fields the stable acp.Capabilities drops, and returns the
// agent's response decoded as the unstable schema, which the facades in this
// package gate on. The client name and version are required, and the
// response's protocolVersion is checked as InitializeWithInfo checks it.
//
// The capabilities that are stable in v1, clientCapabilities.subagents and
// clientCapabilities.plan among them since schema crate 1.20, are fields of
// both schemas, so acp.Connection.InitializeWithInfo announces them too.
func Initialize(ctx context.Context, connection *acp.Connection, capabilities schema.ClientCapabilities, info schema.Implementation) (schema.InitializeResponse, error) {
	var result schema.InitializeResponse
	if info.Name == "" || info.Version == "" {
		return result, fmt.Errorf("client name and version are required")
	}
	request := schema.InitializeRequest{
		ClientCapabilities: &capabilities,
		ClientInfo:         &info,
		ProtocolVersion:    schema.ProtocolVersion(acp.Version),
	}
	var raw json.RawMessage
	if err := connection.Call(ctx, schema.InitializeMethodName, request, &raw); err != nil {
		return result, err
	}
	if err := rpcctl.V1InitializeResult(raw); err != nil {
		return result, err
	}
	return result, json.Unmarshal(raw, &result)
}
