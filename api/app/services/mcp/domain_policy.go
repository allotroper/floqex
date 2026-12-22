package mcp

import (
	"errors"
	"slices"
	"strings"

	model "github.com/allotroper/floqex/api/app/models/mcp"
	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
	"gorm.io/gorm"
)

const (
	domainsDisabled     = "disabled"
	domainsAllowlist    = "allowlist"
	domainsUnrestricted = "unrestricted"
)

type DomainPolicy struct {
	Mode     string   `json:"mode"`
	Hosts    []string `json:"hosts"`
	Revision int64    `json:"revision"`
	Source   string   `json:"source"`
}

func normalizeHosts(mode string, hosts []string) ([]string, error) {
	if hosts == nil || len(hosts) > 256 || (mode == domainsAllowlist && len(hosts) == 0) ||
		(mode != domainsDisabled && mode != domainsAllowlist && mode != domainsUnrestricted) {
		return nil, ErrInvalid
	}
	names := make([]string, 0, len(hosts))
	for _, host := range hosts {
		host = strings.TrimSpace(host)
		if strings.IndexFunc(host, func(r rune) bool { return r > 127 }) >= 0 {
			return nil, ErrInvalid
		}
		host = strings.ToLower(host)
		if !mcpclient.ValidHost(host) {
			return nil, ErrInvalid
		}
		names = append(names, host)
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

// GetDomainPolicy reads the shared row for every operation. Only the initial
// migration state inherits the environment. A missing or damaged row must
// never restore a previously revoked destination.
func GetDomainPolicy(db *gorm.DB) (DomainPolicy, error) {
	var row model.DomainPolicy
	if err := db.Take(&row, 1).Error; err != nil {
		return DomainPolicy{}, err
	}
	if row.Mode == "environment" && row.Revision == 0 && row.Hosts == "" {
		hosts := mcpclient.EnvironmentHosts()
		mode := domainsAllowlist
		if len(hosts) == 0 {
			mode = domainsDisabled
		}
		return DomainPolicy{Mode: mode, Hosts: hosts, Source: "environment"}, nil
	}
	hosts := []string{}
	if row.Hosts != "" {
		hosts = strings.Split(row.Hosts, ",")
	}
	names, err := normalizeHosts(row.Mode, hosts)
	if err != nil || row.Revision < 1 {
		return DomainPolicy{}, ErrDisabled
	}
	return DomainPolicy{Mode: row.Mode, Hosts: names, Revision: row.Revision, Source: "database"}, nil
}

// SetDomainPolicy is called only from the platform administration routes.
// The single conditional update also serializes competing first saves.
func SetDomainPolicy(db *gorm.DB, revision int64, mode string, hosts []string) (DomainPolicy, error) {
	if revision < 0 || revision >= 1<<53-1 {
		return DomainPolicy{}, ErrInvalid
	}
	names, err := normalizeHosts(mode, hosts)
	if err != nil {
		return DomainPolicy{}, err
	}
	if err := changed(db.Model(&model.DomainPolicy{}).Where("id = ? AND revision = ?", 1, revision).
		Updates(map[string]any{"mode": mode, "hosts": strings.Join(names, ","), "revision": revision + 1})); err != nil {
		return DomainPolicy{}, err
	}
	return DomainPolicy{Mode: mode, Hosts: names, Revision: revision + 1, Source: "database"}, nil
}

// Apply the same domain rules before saving, discovering and dispatching.
// A retained list in disabled or unrestricted mode is only an editing aid.
func endpointClient(db *gorm.DB, endpoint string) (Client, error) {
	policy, err := GetDomainPolicy(db)
	if err != nil {
		return nil, ErrDisabled
	}
	hosts := policy.Hosts
	if policy.Mode == domainsDisabled {
		hosts = nil
	}
	cl := client(db.Statement.Context)
	transport, native := cl.(*mcpclient.Client)
	if !native {
		// An injected transport still has to pass the platform policy.
		transport = mcpclient.New()
	}
	transport = transport.WithAllowedHosts(hosts, policy.Mode == domainsUnrestricted)
	switch err := transport.ValidateEndpoint(endpoint); {
	case err == nil:
		if native {
			return transport, nil
		}
		return cl, nil
	case errors.Is(err, mcpclient.ErrDisabled):
		return nil, ErrAllowlistEmpty
	case errors.Is(err, mcpclient.ErrHostNotAllowed):
		return nil, ErrHostNotAllowed
	default:
		return nil, ErrInvalid
	}
}
