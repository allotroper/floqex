package mcp

import (
	model "github.com/allotroper/floqex/api/app/models/mcp"
	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
	"gorm.io/gorm"
)

// Only the API key header is new persistent state. Existing credentials
// remain Bearer tokens, including personal connections with no token yet.
func authType(c model.Connection) string {
	switch {
	case c.APIKeyHeader != "":
		return "api_key"
	case c.AuthMode == "personal" || c.ServiceToken != "":
		return "bearer"
	default:
		return "none"
	}
}

// A saved secret may only be reused for the same endpoint, identity and
// authentication scheme. An explicit "none" clears a service credential.
func authentication(c model.Connection, in ConnectionInput) (header string, reset bool, err error) {
	changed := c.Endpoint != in.Endpoint || c.AuthMode != in.AuthMode
	if in.AuthType == nil {
		// Older clients can rename or disable a key-based service, but
		// cannot silently replace its key with a Bearer credential.
		if in.APIKeyHeader != nil || (c.APIKeyHeader != "" && (changed || in.Token != nil)) {
			return "", false, ErrAuthConfig
		}
		return c.APIKeyHeader, changed || in.Token != nil, nil
	}
	kind := *in.AuthType
	if kind != "api_key" && in.APIKeyHeader != nil && *in.APIKeyHeader != "" {
		return "", false, ErrAuthConfig
	}
	switch kind {
	case "none":
		if in.AuthMode != "service" || (in.Token != nil && *in.Token != "") {
			return "", false, ErrAuthConfig
		}
	case "bearer":
	case "api_key":
		header = c.APIKeyHeader
		if in.APIKeyHeader != nil {
			header, err = mcpclient.NormalizeAPIKeyHeader(*in.APIKeyHeader)
			if err != nil {
				return "", false, ErrAuthConfig
			}
		} else if header == "" {
			header = "x-api-key"
		}
	default:
		return "", false, ErrAuthConfig
	}
	reset = changed || authType(c) != kind || header != c.APIKeyHeader || in.Token != nil
	if in.AuthMode == "service" && kind != "none" && (reset || c.ServiceToken == "") &&
		(in.Token == nil || *in.Token == "") {
		return "", false, ErrAuthConfig
	}
	return header, reset, nil
}

func connectionClient(db *gorm.DB, c model.Connection) (Client, error) {
	cl, err := endpointClient(db, c.Endpoint)
	if err != nil || c.APIKeyHeader == "" {
		return cl, err
	}
	transport, ok := cl.(*mcpclient.Client)
	if !ok {
		// Never fall back to a transport that sends keys as Bearer tokens.
		return nil, ErrDisabled
	}
	keyClient, err := transport.WithAPIKeyHeader(c.APIKeyHeader)
	if err != nil {
		return nil, ErrDisabled
	}
	return keyClient, nil
}
