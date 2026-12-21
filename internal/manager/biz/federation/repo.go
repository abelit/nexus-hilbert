package federation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/federation"
)

// ErrUpstream marks a failure of the external system or an unusable stored
// credential. The HTTP layer maps it to 502; it is never presented as an
// empty result.
var ErrUpstream = errors.New("federation: upstream failure")

// ErrCredentialUndecryptable means the stored credential cannot be decrypted
// (typically after a secret-key rotation). Callers must ask the administrator
// to re-save the connection rather than treating it as an empty credential.
var ErrCredentialUndecryptable = errors.New("federation: stored credential cannot be decrypted; re-save the connection")

// Credentials is decrypted connection material. It never appears in a DTO.
type Credentials struct {
	Token    string
	Username string
	Password string
}

// CredentialCipher decrypts a stored AuthCipher value. cmd/nexus-hilbert
// injects the secretbox adapter through Crypto.
type CredentialCipher interface {
	Decrypt(cipher string) (string, error)
}

// OpenCredentials decrypts one stored AuthCipher and decodes the shared
// token/username/password JSON payload. The schema lives here only so other
// bounded contexts (for example alert binding preview forwarding) reuse it
// instead of re-declaring credential fields.
func OpenCredentials(cipher string, crypto CredentialCipher) (Credentials, error) {
	if cipher == "" {
		return Credentials{}, nil
	}
	if crypto == nil {
		return Credentials{}, ErrCredentialUndecryptable
	}
	plain, err := crypto.Decrypt(cipher)
	if err != nil {
		return Credentials{}, fmt.Errorf("%w: %v", ErrCredentialUndecryptable, err)
	}
	var stored struct {
		Token    string `json:"token"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal([]byte(plain), &stored); err != nil {
		return Credentials{}, fmt.Errorf("%w: invalid credential JSON", ErrCredentialUndecryptable)
	}
	return Credentials{Token: stored.Token, Username: stored.Username, Password: stored.Password}, nil
}

// QueryRequest is one upstream page request.
type QueryRequest struct {
	Table     string
	StartDate string
	EndDate   string
	Days      int
	Page      int
	PageSize  int
	Filters   []string
	OrFilters []string
}

// QueryPage is the normalized upstream result.
type QueryPage struct {
	Table     string
	TimeRange string
	Total     int
	Page      int
	PageSize  int
	Pages     int
	Items     []json.RawMessage
	Filters   json.RawMessage
}

// ProbeConfig describes an unsaved or saved connection for a health probe.
type ProbeConfig struct {
	Kind           string
	BaseURL        string
	APIPath        string
	Method         string
	FixedParams    map[string][]string
	AuthType       string
	Credentials    Credentials
	TimeoutSeconds int
	MaxPageSize    int
	DefaultTable   string
}

// Repository is the persistence seam consumed by the use case. The concrete
// implementation lives in internal/manager/data/federation/store.
type Repository interface {
	ListConnections(ctx context.Context, kind string) ([]model.Connection, error)
	GetConnection(ctx context.Context, id uint64) (*model.Connection, error)
	CreateConnection(ctx context.Context, conn *model.Connection) error
	UpdateConnection(ctx context.Context, conn *model.Connection) error
	DeleteConnection(ctx context.Context, id uint64, cascade bool) error
	ClearDefaultConnection(ctx context.Context, kind string, exceptID uint64) error

	ListMappings(ctx context.Context, kind string, ciTypeID uint64) ([]model.CIMapping, error)
	GetMapping(ctx context.Context, id uint64) (*model.CIMapping, error)
	CreateMapping(ctx context.Context, mapping *model.CIMapping) error
	UpdateMapping(ctx context.Context, mapping *model.CIMapping) error
	DeleteMapping(ctx context.Context, id uint64) error

	ListFilters(ctx context.Context, kind string) ([]model.CenterFilter, error)
	GetFilter(ctx context.Context, kind, key string) (*model.CenterFilter, error)
	SaveFilter(ctx context.Context, filter *model.CenterFilter) error
	DeleteFilter(ctx context.Context, kind, key string) error
	CountBadgeFilters(ctx context.Context, kind, exceptKey string) (int64, error)

	ListColumns(ctx context.Context, kind string) ([]model.DisplayColumn, error)
	ReplaceColumns(ctx context.Context, kind string, columns []model.DisplayColumn) error
}

// CMDBType is the narrow projection of a CMDB model needed by the settings
// selector.
type CMDBType struct {
	ID    uint64
	Name  string
	Alias string
}

// CMDBInstance is the narrow projection of one CI. Values is keyed by
// attribute name (the CMDB API's default ret_key).
type CMDBInstance struct {
	ID     uint64
	TypeID uint64
	Values map[string]any
}

// CMDBReader resolves CI data without importing internal/cmdb. cmd/nexus-hilbert
// implements it over the caller-authenticated CMDB HTTP client.
type CMDBReader interface {
	GetInstance(ctx context.Context, id uint64) (*CMDBInstance, error)
	ListCITypes(ctx context.Context) ([]CMDBType, error)
}

// SourceQuerier performs the read-only upstream calls. Implementations must
// use conn.AuthCipher, never a plaintext credential.
type SourceQuerier interface {
	Query(ctx context.Context, conn *model.Connection, req QueryRequest) (*QueryPage, error)
	Probe(ctx context.Context, cfg ProbeConfig) error
}
