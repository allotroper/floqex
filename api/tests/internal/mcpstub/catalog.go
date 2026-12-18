// Package mcpstub provides an isolated catalog and a controllable write receipt.
package mcpstub

import (
	"context"
	"encoding/json"
	"sync/atomic"

	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
)

type Catalog struct {
	*mcpclient.Client
	Calls      atomic.Int32
	BeforeCall func()
	Dispatch   func(context.Context, string, string) (string, error)
}

func (*Catalog) ValidateEndpoint(string) error { return nil }
func (c *Catalog) ListTools(context.Context, string, string) ([]mcpclient.Tool, error) {
	if c.BeforeCall != nil {
		c.BeforeCall()
	}
	var tools []mcpclient.Tool
	for _, name := range []string{"lookup", "save_draft", "set_price", "delete"} {
		tools = append(tools, mcpclient.Tool{Name: name, Description: "Product " + name, InputSchema: json.RawMessage(`{"type":"object","required":["sku"],"properties":{"sku":{"type":"string"}},"additionalProperties":false}`)})
	}
	return tools, nil
}
func (c *Catalog) CallTool(ctx context.Context, endpoint, token, name string, args json.RawMessage) (string, error) {
	c.Calls.Add(1)
	var input struct {
		SKU string `json:"sku"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return "", err
	}
	if c.Dispatch != nil {
		return c.Dispatch(ctx, name, input.SKU)
	}
	return "private-receipt-" + input.SKU, nil
}
