package ingest

import (
	"crypto/sha256"
	"encoding/json"
	"time"
)

// Envelope is the Alertmanager webhook v4 batch envelope.
type Envelope struct {
	Version           string            `json:"version"`
	GroupKey          string            `json:"groupKey"`
	TruncatedAlerts   int               `json:"truncatedAlerts"`
	Status            string            `json:"status"`
	Receiver          string            `json:"receiver"`
	GroupLabels       map[string]string `json:"groupLabels"`
	CommonLabels      map[string]string `json:"commonLabels"`
	CommonAnnotations map[string]string `json:"commonAnnotations"`
	ExternalURL       string            `json:"externalURL"`
	Alerts            []json.RawMessage `json:"alerts"`
}

// SourceBinding is the server-trusted configuration binding for a logical
// Alertmanager source. Tokens are stored only as SHA-256 digests.
type SourceBinding struct {
	// TokenDigests holds every accepted bearer token digest (current plus any
	// previous rotation token). CurrentTokenConfigured records whether the
	// server binding actually has a non-empty current token: previous tokens
	// must never enable the endpoint on their own.
	TokenDigests           [][32]byte
	CurrentTokenConfigured bool
	DomainID               string
	OriginID               string
	Mode                   string
	// ActiveWritesEnabled is the explicit server-side gate for M2 formal
	// mirror writes. It defaults to false so merely changing Mode to active
	// cannot enable formal incident writes before sign-off.
	ActiveWritesEnabled bool
	ClusterUID          string
	ClusterLabel        string
	ClusterMap          map[string]string
	AllowedEnvironments map[string]struct{}
	PolicyVersion       string
	MappingVersion      string
	ExpectedControls    []string
	WatchdogRepeat      time.Duration
	WatchdogGrace       time.Duration
}

// Scope returns the server-managed ingest scope "<mode>:<domain>".
func (b SourceBinding) Scope() string {
	mode := b.Mode
	if mode == "" {
		mode = "shadow"
	}
	return mode + ":" + b.DomainID
}

// Result is the per-batch outcome envelope.
type Result struct {
	Received    int `json:"received"`
	Created     int `json:"created"`
	Reopened    int `json:"reopened"`
	Resolved    int `json:"resolved"`
	Duplicate   int `json:"duplicate"`
	Stale       int `json:"stale"`
	Control     int `json:"control"`
	Quarantined int `json:"quarantined"`
}

func (r *Result) add(other Result) {
	r.Received += other.Received
	r.Created += other.Created
	r.Reopened += other.Reopened
	r.Resolved += other.Resolved
	r.Duplicate += other.Duplicate
	r.Stale += other.Stale
	r.Control += other.Control
	r.Quarantined += other.Quarantined
}

// QuarantineEntry is a bounded, sanitized record of one rejected item.
type QuarantineEntry struct {
	Index   int    `json:"index"`
	Reason  string `json:"reason"`
	Summary string `json:"summary,omitempty"`
}

// ItemKind classifies one parsed alert item (mutually exclusive paths).
type ItemKind int

const (
	ItemBusiness ItemKind = iota
	ItemControl
	ItemQuarantine
)

// ParsedItem is the classification result of one alerts[i] element.
type ParsedItem struct {
	Index       int
	Kind        ItemKind
	Business    *BusinessCommand
	Control     *ControlCommand
	Quarantine  *QuarantineEntry
	Fingerprint string
}

// BusinessCommand is the normalized command for a five-level business alert.
type BusinessCommand struct {
	Scope           string
	OriginID        string
	ClusterUID      string
	SignalKey       string
	EpisodeKey      string
	MappingVersion  string
	PolicyVersion   string
	Status          string // firing | resolved
	Start           time.Time
	End             time.Time
	EndEstimated    bool
	RuleName        string
	DisplayName     string
	RawSeverity     string
	Severity        string
	RawLevel        *string
	LevelConflict   bool
	Actionable      string
	ContextOnly     bool
	QualityFlags    []string
	Category        string
	SignalDim       string
	Title           string
	Summary         string
	Description     string
	RunbookURL      string
	Fingerprint     string
	FullLabels      map[string]string
	FullAnnotations map[string]string
}

func (b *BusinessCommand) DedupeKey() string { return DedupeKey(b.SignalKey) }

// ControlCommand is the normalized command for a severity=none control item.
type ControlCommand struct {
	Scope          string
	OriginID       string
	ClusterUID     string
	SignalKey      string
	EpisodeKey     string
	MappingVersion string
	PolicyVersion  string
	Status         string
	Start          time.Time
	End            time.Time
	EndEstimated   bool
	RuleName       string
	DisplayName    string
	ControlType    string
	RawSeverity    string
	RawLevel       *string
	QualityFlags   []string
	Fingerprint    string
	FullLabels     map[string]string
}

// MirrorIncidentRefresh carries the fields refreshed on a new mirrored round.
// FirstFiredAt is intentionally absent: the instance keeps its first trigger.
type MirrorIncidentRefresh struct {
	Title           string
	Rule            string
	RuleName        string
	Severity        string
	Summary         string
	Description     string
	LabelsJSON      string
	AnnotationsJSON string
	RunbookURL      string
	FiredAt         time.Time
}

// TokenDigest returns the SHA-256 digest used for bearer authentication.
func TokenDigest(token string) [32]byte { return sha256.Sum256([]byte(token)) }
