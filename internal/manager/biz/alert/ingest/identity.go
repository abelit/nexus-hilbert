package ingest

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"sort"
	"time"
)

const (
	// MappingVersionAMv1 identifies the Alertmanager v4 identity encoding.
	MappingVersionAMv1 = "am-v1"
)

// canonicalWriter length-prefixes each field so concatenation cannot collide.
type canonicalWriter struct {
	buf []byte
}

func (w *canonicalWriter) str(s string) {
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(s)))
	w.buf = append(w.buf, n[:]...)
	w.buf = append(w.buf, s...)
}

func (w *canonicalWriter) int64(v int64) {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(v))
	w.buf = append(w.buf, b[:]...)
}

func (w *canonicalWriter) int32(v int32) {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], uint32(v))
	w.buf = append(w.buf, b[:]...)
}

// CanonicalLabels encodes the full raw label set in a deterministic,
// unambiguous form. Keys are sorted by raw UTF-8 bytes; values preserve case
// and whitespace because identity must be computed before any normalization.
func CanonicalLabels(labels map[string]string) []byte {
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	w := &canonicalWriter{}
	w.str("labels")
	w.int32(int32(len(keys)))
	for _, k := range keys {
		w.str(k)
		w.str(labels[k])
	}
	return w.buf
}

// SignalKey = SHA-256 hex of (version, domain, origin, cluster, sorted labels).
// The run mode is intentionally not part of the key; shadow/active isolation is
// carried by the scope column so M2 promotion does not require re-keying.
func SignalKey(domainID, originID, clusterUID string, labels map[string]string) string {
	w := &canonicalWriter{}
	w.str("am-v1")
	w.str(domainID)
	w.str(originID)
	w.str(clusterUID)
	w.buf = append(w.buf, CanonicalLabels(labels)...)
	sum := sha256.Sum256(w.buf)
	return hex.EncodeToString(sum[:])
}

// EpisodeKey = SHA-256 hex of (signal key, UTC start seconds, UTC start nanos).
func EpisodeKey(signalKey string, startsAt time.Time) string {
	u := startsAt.UTC()
	w := &canonicalWriter{}
	w.str("am-episode-v1")
	w.str(signalKey)
	w.int64(u.Unix())
	w.int32(int32(u.Nanosecond()))
	sum := sha256.Sum256(w.buf)
	return hex.EncodeToString(sum[:])
}

// DedupeKey returns the M2-compatible instance dedupe key prefix.
func DedupeKey(signalKey string) string { return "prometheus:v1:" + signalKey }
