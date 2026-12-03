package discovery

import (
	"context"
	"fmt"
	"strings"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	discoverymodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/discovery"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/secretbox"
)

// The credential layer: what a discovery runs with.
//
// AN ACCOUNT IS A SECRET AND A NAME. cantor encrypted the `secret` and
// `password` entries of its config and decrypted them on the way out — for any
// privileged caller, and for the agent that pulls the rule. Everything about
// this file follows from that: the secret is sealed when it is written, it is
// NEVER returned by a read, and the one path that needs the plaintext — the
// agent's rule pull — is the next increment's, where a value that cannot be
// decrypted must fail rather than be sent.
//
// CANTOR'S READ PATH HANDED BACK THE CIPHERTEXT WHEN DECRYPTION FAILED. It
// logged and left `config['secret']` as the stored blob, so the console showed
// `v1:...` in a password field — and saving that form again sealed the
// ciphertext, which is double encryption as a side effect of pressing save. The
// port does not decrypt on a read at all, so the state cannot arise.

// The config keys that are credentials.
const (
	// AccountSecretKey is a cloud access key's secret.
	AccountSecretKey = "secret"

	// AccountPasswordKey is a login password.
	AccountPasswordKey = "password"

	// AccountKeyKey is a cloud access-key id. The agent compiler already treats
	// it as secret material; sealing it keeps the console from handing a whole
	// cloud credential back on a read.
	AccountKeyKey = "key"

	// AccountCommunityKey is an SNMP community string. Like `key`, it is
	// credential material even though it is short enough to look harmless.
	AccountCommunityKey = "community"

	// AccountSessionTokenKey is reserved for temporary cloud credentials. The
	// first cloud adapters use long-lived access keys, but imported data may
	// already carry a token; sealing and stripping it here keeps that future
	// field from becoming a plaintext read path.
	AccountSessionTokenKey = "session_token"
)

// credentialKeys are the entries sealed at rest, in a stable order.
var credentialKeys = []string{
	AccountPasswordKey, AccountSecretKey, AccountKeyKey, AccountCommunityKey,
	AccountSessionTokenKey,
}

// Account is one credential as the API presents it.
//
// THE CONFIG COMES BACK WITHOUT ITS SECRETS, and with flags saying whether each
// is set. That is the same posture the password attributes and the webhook
// authorization take: a caller learns that a credential exists and can replace
// it, and cannot read it back.
type Account struct {
	ID    model.ID  `json:"id"`
	Name  string    `json:"name"`
	AdrID model.ID  `json:"adr_id,omitempty"`
	UID   *model.ID `json:"uid,omitempty"`

	Config map[string]any `json:"config"`

	HasSecret    bool `json:"has_secret"`
	HasPassword  bool `json:"has_password"`
	HasKey       bool `json:"has_key"`
	HasCommunity bool `json:"has_community"`
}

// AccountInput is one write of an account.
//
// A NIL CONFIG'S CREDENTIALS ARE LEFT ALONE. The read path does not return
// them, so a console that round-trips what it read sends a config without them;
// treating the absence as "clear" would wipe the credential on every save. An
// explicitly EMPTY entry is different, and clears it — see sealAccountConfig.
type AccountInput struct {
	ID     model.ID
	Name   string
	Config map[string]any
}

// AccountUpsertResult is what a rule's account write did.
type AccountUpsertResult struct {
	Accounts []Account `json:"accounts"`

	// Removed are the accounts the write took away, by name.
	Removed []string `json:"removed,omitempty"`
}

// ListAccounts returns a rule's accounts, without their secrets.
func (u *Usecase) ListAccounts(ctx context.Context, ruleRef string) ([]Account, error) {
	if u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	rule, err := u.resolveRule(ctx, ruleRef)
	if err != nil {
		return nil, err
	}
	if rule == nil {
		return nil, fmt.Errorf("%w: %s", ErrRuleNotFound, ruleRef)
	}
	rows, err := u.repo.ListAccounts(ctx, rule.ID)
	if err != nil {
		return nil, err
	}
	out := make([]Account, 0, len(rows))
	for _, row := range rows {
		out = append(out, renderAccount(row))
	}
	return out, nil
}

// GetAccount returns one account, without its secrets.
func (u *Usecase) GetAccount(ctx context.Context, id model.ID) (*Account, error) {
	if u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	row, err := u.repo.LoadAccount(ctx, id)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, fmt.Errorf("%w: account %d", errs.ErrNotFound, id)
	}
	view := renderAccount(*row)
	return &view, nil
}

// UpsertAccounts makes a rule's account set exactly the ones named.
//
// A FULL REPLACE, which is what the console sends: its account list is one form
// whose save is the whole set. Per-account calls would make deleting one a
// request the console has to remember to make — and forgetting it leaves a
// credential the operator believes they removed.
//
// ONLY THE OWNER WRITES A CREDENTIAL. An account belongs to the person who
// created it, and someone else editing it would be putting a secret into
// another operator's rule, which then runs with it.
func (u *Usecase) UpsertAccounts(ctx context.Context, ruleRef string, in []AccountInput, actor Actor) (*AccountUpsertResult, error) {
	if u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	rule, err := u.resolveRule(ctx, ruleRef)
	if err != nil {
		return nil, err
	}
	if rule == nil {
		return nil, fmt.Errorf("%w: %s", ErrRuleNotFound, ruleRef)
	}

	existing, err := u.repo.ListAccounts(ctx, rule.ID)
	if err != nil {
		return nil, err
	}
	byID := make(map[model.ID]discoverymodel.Account, len(existing))
	for _, row := range existing {
		byID[row.ID] = row
	}

	writes := make([]AccountWrite, 0, len(in))
	seen := map[string]bool{}
	for i, item := range in {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			return nil, fmt.Errorf("%w: account %d", ErrAccountNameRequired, i+1)
		}
		if seen[name] {
			return nil, fmt.Errorf("%w: %q appears twice", ErrAccountNameRequired, name)
		}
		seen[name] = true

		prior, isExisting := discoverymodel.Account{}, false
		if item.ID != 0 {
			prior, isExisting = byID[item.ID]
			if !isExisting {
				// An id that names nothing: the console's list is stale. It is
				// refused rather than turned into a create, because a create
				// would silently give the account a new owner.
				return nil, fmt.Errorf("%w: account %d", errs.ErrNotFound, item.ID)
			}
		}
		if isExisting {
			if !mayWriteCredential(prior, item.Config, actor) {
				return nil, fmt.Errorf("%w: %q", ErrAccountSecretNotYours, prior.Name)
			}
		}

		sealed, err := sealAccountConfig(item.Config, prior.Config)
		if err != nil {
			return nil, err
		}
		write := AccountWrite{ID: item.ID, Name: name, Config: sealed}
		if isExisting && prior.UID != nil {
			write.UID = *prior.UID
		} else {
			write.UID = actor.UserID
		}
		writes = append(writes, write)
	}

	removed, err := u.repo.ReplaceAccountsForRule(ctx, rule.ID, writes, actor.UserID)
	if err != nil {
		return nil, err
	}

	rows, err := u.repo.ListAccounts(ctx, rule.ID)
	if err != nil {
		return nil, err
	}
	out := &AccountUpsertResult{Accounts: make([]Account, 0, len(rows))}
	for _, row := range rows {
		out.Accounts = append(out.Accounts, renderAccount(row))
	}
	_ = removed
	return out, nil
}

// DeleteAccount removes one account.
func (u *Usecase) DeleteAccount(ctx context.Context, id model.ID, actor Actor) error {
	if u.repo == nil {
		return errs.ErrNotWiredYet
	}
	row, err := u.repo.LoadAccount(ctx, id)
	if err != nil {
		return err
	}
	if row == nil {
		return fmt.Errorf("%w: account %d", errs.ErrNotFound, id)
	}
	if !ownsAccount(*row, actor) {
		return fmt.Errorf("%w: %q", ErrAccountSecretNotYours, row.Name)
	}
	removed, err := u.repo.DeleteAccount(ctx, id)
	if err != nil {
		return err
	}
	if !removed {
		return fmt.Errorf("%w: account %d", errs.ErrNotFound, id)
	}
	return nil
}

// renderAccount strips the credential entries and reports whether they were
// there.
//
// THE STRIPPING IS THE READ PATH'S WHOLE JOB. It is one function so no endpoint
// can forget it, which is the same reason the instance layer's secret filter
// lives in one place.
func renderAccount(row discoverymodel.Account) Account {
	view := Account{
		ID: row.ID, Name: row.Name,
		AdrID:  derefID(row.AdrID),
		UID:    row.UID,
		Config: map[string]any{},
	}
	for k, v := range row.Config {
		switch k {
		case AccountSecretKey:
			view.HasSecret = isSet(v)
		case AccountPasswordKey:
			view.HasPassword = isSet(v)
		case AccountKeyKey:
			view.HasKey = isSet(v)
		case AccountCommunityKey:
			view.HasCommunity = isSet(v)
		case AccountSessionTokenKey:
			// Reserved for temporary cloud credentials; not editable yet, so it
			// is stripped without a flag rather than leaked through the default
			// branch.
		case "nodes":
			view.Config[k] = sanitizeNodesForRead(v)
		default:
			view.Config[k] = v
		}
	}
	return view
}

// nodeMaps accepts the two shapes a decoded `nodes` array takes: []any from
// JSON, or []map[string]any from a caller building a write in Go.
func nodeMaps(raw any) ([]map[string]any, bool) {
	switch value := raw.(type) {
	case []map[string]any:
		return value, true
	case []any:
		out := make([]map[string]any, 0, len(value))
		for _, item := range value {
			node, ok := item.(map[string]any)
			if !ok {
				return nil, false
			}
			out = append(out, node)
		}
		return out, true
	default:
		return nil, false
	}
}

func nodeIP(node map[string]any) string {
	ip, _ := node["ip"].(string)
	return strings.TrimSpace(ip)
}

// sanitizeNodesForRead removes every node-level community and says whether one
// was set. The console needs to know a credential exists, never what it is.
func sanitizeNodesForRead(raw any) any {
	nodes, ok := nodeMaps(raw)
	if !ok {
		return raw
	}
	out := make([]any, 0, len(nodes))
	for _, node := range nodes {
		copy := make(map[string]any, len(node))
		for key, value := range node {
			if key == AccountCommunityKey {
				continue
			}
			copy[key] = value
		}
		if isSet(node[AccountCommunityKey]) {
			copy["has_community"] = true
		}
		out = append(out, copy)
	}
	return out
}

// mentionsCredential reports whether a write touches credential material.
//
// PRESENCE, NOT NON-EMPTINESS. Sending `secret: ""` is how the console clears a
// credential, so it must require the same ownership as replacing one.
func mentionsCredential(incoming map[string]any) bool {
	if incoming == nil {
		return false
	}
	for _, key := range credentialKeys {
		if _, present := incoming[key]; present {
			return true
		}
	}
	if _, present := incoming["_reference"]; present {
		return true
	}
	if _, present := incoming["reference"]; present {
		return true
	}
	if nodes, ok := nodeMaps(incoming["nodes"]); ok {
		for _, node := range nodes {
			if _, present := node[AccountCommunityKey]; present {
				return true
			}
		}
	}
	return false
}

// sealNodeCommunities applies the same absent/empty/value rules as a top-level
// credential, keyed by node IP so a round-tripped read does not erase an
// untouched community.
func sealNodeCommunities(incoming, stored map[string]any) (any, bool, error) {
	raw, present := incoming["nodes"]
	if !present {
		return nil, false, nil
	}
	if raw == nil {
		return []any{}, true, nil
	}
	nodes, ok := nodeMaps(raw)
	if !ok {
		return nil, false, fmt.Errorf("%w: nodes must be a list", errs.ErrInvalid)
	}
	prior := map[string]string{}
	if storedNodes, ok := nodeMaps(stored["nodes"]); ok {
		for _, node := range storedNodes {
			if isSet(node[AccountCommunityKey]) {
				prior[nodeIP(node)] = fmt.Sprint(node[AccountCommunityKey])
			}
		}
	}
	out := make([]any, 0, len(nodes))
	for _, node := range nodes {
		copy := make(map[string]any, len(node))
		for key, value := range node {
			if key == "has_community" {
				continue
			}
			copy[key] = value
		}
		ip := nodeIP(copy)
		text := ""
		if rawCommunity, has := copy[AccountCommunityKey]; has && rawCommunity != nil {
			text = strings.TrimSpace(fmt.Sprint(rawCommunity))
		}
		switch {
		case text != "":
			if prior[ip] == text {
				copy[AccountCommunityKey] = text
				break
			}
			sealed, err := secretbox.Encrypt(text)
			if err != nil {
				return nil, false, fmt.Errorf("cmdb discovery: seal node community: %w", err)
			}
			copy[AccountCommunityKey] = sealed
		case prior[ip] != "":
			// Absent or empty means "leave the stored community alone", because
			// a read never returned it and a round-tripped form cannot resend it.
			copy[AccountCommunityKey] = prior[ip]
		default:
			delete(copy, AccountCommunityKey)
		}
		out = append(out, copy)
	}
	return out, true, nil
}

// sealAccountConfig encrypts the credential entries of a config.
//
// THREE CASES, and telling them apart is what keeps a credential alive:
//
//   - the key is ABSENT from the caller's config — the credential is KEPT as it
//     is, because a read never returned it and a round-tripped form therefore
//     never sends it back;
//   - the key is present and EMPTY — the credential is CLEARED, which is how an
//     operator removes one;
//   - the key is present with a value — it is REPLACED, and sealed.
//
// A VALUE THAT IS ALREADY SEALED IS CARRIED THROUGH rather than sealed again.
// This is the defect the trigger credentials taught: sealing a stored
// ciphertext destroys the credential while leaving a value that still looks
// like one, so nothing reports it.
func sealAccountConfig(incoming, stored map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(incoming)+len(stored))
	for k, v := range stored {
		out[k] = v
	}
	for k, v := range incoming {
		out[k] = v
	}
	// READ-ONLY FLAGS ARE NOT CONFIGURATION. A console that round-trips a
	// rendered node must not turn `has_community` into a stored key.
	for _, key := range []string{"has_secret", "has_password", "has_key", "has_community", "reference_account_id"} {
		delete(out, key)
	}

	// One reference key, and an empty one means "no reference". An empty string
	// used to reach openCredentials as id 0 and break the collector's poll.
	if raw, ok := incoming["reference"]; ok {
		if _, has := incoming["_reference"]; !has {
			out["_reference"] = raw
		}
		delete(out, "reference")
	}
	if raw, ok := out["reference"]; ok {
		if _, has := out["_reference"]; !has {
			out["_reference"] = raw
		}
		delete(out, "reference")
	}
	if raw, ok := out["_reference"]; ok {
		if id := toModelID(raw); id == 0 {
			delete(out, "_reference")
		} else {
			out["_reference"] = fmt.Sprint(id)
		}
	}

	for _, key := range credentialKeys {
		raw, mentioned := incoming[key]
		if !mentioned {
			continue
		}
		text, _ := raw.(string)
		if strings.TrimSpace(text) == "" {
			// Present and empty: the operator cleared it.
			delete(out, key)
			continue
		}
		if prior, ok := stored[key].(string); ok && prior != "" && prior == text {
			// A caller that sent the STORED ciphertext back means "leave it".
			// cantor's read path handed the ciphertext out whenever decryption
			// failed, so a client that round-trips what it read sends one — and
			// sealing it again is how a credential is destroyed while still
			// looking sealed.
			out[key] = text
			continue
		}
		sealed, err := secretbox.Encrypt(text)
		if err != nil {
			return nil, fmt.Errorf("cmdb discovery: seal %s: %w", key, err)
		}
		out[key] = sealed
	}
	if nodes, present, err := sealNodeCommunities(incoming, stored); err != nil {
		return nil, err
	} else if present {
		out["nodes"] = nodes
	}
	return out, nil
}

// mayWriteCredential reports whether a caller may replace an account's secret.
func mayWriteCredential(prior discoverymodel.Account, incoming map[string]any, actor Actor) bool {
	if incoming == nil {
		return true
	}
	if !mentionsCredential(incoming) {
		return true
	}
	return ownsAccount(prior, actor)
}

// ownsAccount reports whether the caller owns an account.
//
// AN ACCOUNT WITH NO OWNER IS NOBODY'S, and cantor let anyone write it — the
// same shape as the model-ownership gap the port closed elsewhere. Here it is
// closed by treating an ownerless account as administrable only: a credential
// that nobody set is a credential nobody should be replacing on somebody
// else's behalf.
func ownsAccount(row discoverymodel.Account, actor Actor) bool {
	if row.UID == nil {
		return actor.IsAdmin
	}
	return *row.UID == actor.UserID || actor.IsAdmin
}

// isSet reports whether a stored credential entry holds anything.
func isSet(raw any) bool {
	if raw == nil {
		return false
	}
	return strings.TrimSpace(fmt.Sprint(raw)) != ""
}

func derefID(id *model.ID) model.ID {
	if id == nil {
		return 0
	}
	return *id
}
