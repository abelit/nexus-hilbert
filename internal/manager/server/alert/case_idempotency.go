package alert

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

const (
	caseIdempotencyTTL  = 30 * 24 * time.Hour
	maxCaseRequestBody  = 1 << 20
	maxIdempotencyKeyLn = 128
)

// CaseIdempotencyStore is implemented by the alert data layer. It reserves a
// key before a mutation, stores a successful response for replay, and releases
// reservations for non-2xx responses.
type CaseIdempotencyStore interface {
	BeginCaseIdempotency(ctx context.Context, owner, operation, key, requestHash string, now, expiresAt time.Time) (*model.CaseIdempotencyKey, bool, error)
	CompleteCaseIdempotency(ctx context.Context, id uint64, status int, body []byte, now time.Time) error
	DeleteCaseIdempotency(ctx context.Context, id uint64) error
}

// WithCaseIdempotency enables required Idempotency-Key handling for case write
// routes. Leaving it unset keeps unit-test and minimal embedded handlers
// compatible; production wiring always sets it.
func (h *Handler) WithCaseIdempotency(store CaseIdempotencyStore) *Handler {
	h.caseIdem = store
	return h
}

type caseResponseCapture struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (w *caseResponseCapture) WriteHeader(code int) {
	if w.status != 0 {
		return
	}
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *caseResponseCapture) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(p)
	if n > 0 {
		_, _ = w.body.Write(p[:n])
	}
	return n, err
}

func (h *Handler) withCaseIdempotency(next http.HandlerFunc) http.HandlerFunc {
	if h.caseIdem == nil {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) {
		caller, ok := callerFromRequest(r)
		if !ok {
			next(w, r)
			return
		}
		key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		if key == "" || len(key) > maxIdempotencyKeyLn {
			writeErr(w, fmt.Errorf("%w: Idempotency-Key header is required (1-%d characters)", errs.ErrInvalid, maxIdempotencyKeyLn))
			return
		}
		body, err := readCaseRequestBody(r)
		if err != nil {
			writeErr(w, err)
			return
		}
		hash := caseRequestHash(r.Method, r.URL.Path, body)
		operation := r.Method + " " + r.URL.Path
		owner := fmt.Sprintf("user:%d", caller.UserID)
		now := time.Now().UTC()
		expires := now.Add(caseIdempotencyTTL)
		rec, created, err := h.caseIdem.BeginCaseIdempotency(r.Context(), owner, operation, key, hash, now, expires)
		if err != nil {
			writeErr(w, err)
			return
		}
		if !created {
			if rec.RequestHash != hash {
				writeErr(w, fmt.Errorf("%w: Idempotency-Key was already used with different content", errs.ErrConflict))
				return
			}
			if rec.Status != model.CaseIdempotencyCompleted {
				writeErr(w, fmt.Errorf("%w: idempotent request is still in progress", errs.ErrConflict))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Idempotency-Replayed", "true")
			w.WriteHeader(rec.ResponseStatus)
			_, _ = w.Write([]byte(rec.ResponseBody))
			return
		}

		capture := &caseResponseCapture{ResponseWriter: w}
		next(capture, r)
		status := capture.status
		if status == 0 {
			status = http.StatusOK
		}
		persistCtx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
		defer cancel()
		if status >= 200 && status < 300 {
			if err := h.caseIdem.CompleteCaseIdempotency(persistCtx, rec.ID, status, capture.body.Bytes(), time.Now().UTC()); err != nil {
				slog.Default().Warn("case idempotency completion failed", slog.Any("err", err))
			}
			return
		}
		if err := h.caseIdem.DeleteCaseIdempotency(persistCtx, rec.ID); err != nil {
			slog.Default().Warn("case idempotency cleanup failed", slog.Any("err", err))
		}
	}
}

func readCaseRequestBody(r *http.Request) ([]byte, error) {
	if r.Body == nil {
		return nil, nil
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, maxCaseRequestBody+1))
	if err != nil {
		return nil, errors.Join(errs.ErrInvalid, err)
	}
	_ = r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(b))
	if len(b) > maxCaseRequestBody {
		return nil, fmt.Errorf("%w: request body exceeds 1MiB", errs.ErrInvalid)
	}
	return b, nil
}

func caseRequestHash(method, path string, body []byte) string {
	canonical := bytes.TrimSpace(body)
	if len(canonical) == 0 {
		canonical = []byte("{}")
	} else {
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err == nil {
			var extra any
			if err := dec.Decode(&extra); errors.Is(err, io.EOF) {
				if b, merr := json.Marshal(v); merr == nil {
					canonical = b
				}
			}
		}
	}
	h := sha256.New()
	_, _ = h.Write([]byte(method))
	_, _ = h.Write([]byte("\n"))
	_, _ = h.Write([]byte(path))
	_, _ = h.Write([]byte("\n"))
	_, _ = h.Write(canonical)
	return hex.EncodeToString(h.Sum(nil))
}
