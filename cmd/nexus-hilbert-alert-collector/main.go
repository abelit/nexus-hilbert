// Command nexus-hilbert-alert-collector submits non-Prometheus probe and
// critical-transaction observations to the existing case recovery-checks API.
//
// It reads NDJSON records from stdin or -input, validates them locally, and
// POSTs each record with an idempotency key. It never logs tokens, summaries,
// or response bodies.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	maxRecordBytes = 256 << 10
	maxRecords     = 1000
	apiPrefix      = "/api/v1/alert-cases/"
)

type record struct {
	CaseID         uint64   `json:"case_id"`
	IdempotencyKey string   `json:"idempotency_key,omitempty"`
	CheckType      string   `json:"check_type"`
	Target         string   `json:"target,omitempty"`
	Status         string   `json:"status"`
	Source         string   `json:"source,omitempty"`
	PolicyVersion  string   `json:"policy_version,omitempty"`
	Summary        string   `json:"summary,omitempty"`
	EvidenceRef    string   `json:"evidence_ref,omitempty"`
	ErrorRate      *float64 `json:"error_rate,omitempty"`
	LatencyMs      *float64 `json:"latency_ms,omitempty"`
	ObservedAt     string   `json:"observed_at,omitempty"`
	ValidUntil     string   `json:"valid_until,omitempty"`
}

type payload struct {
	CheckType     string   `json:"check_type"`
	Target        string   `json:"target,omitempty"`
	Status        string   `json:"status"`
	Source        string   `json:"source,omitempty"`
	PolicyVersion string   `json:"policy_version,omitempty"`
	Summary       string   `json:"summary,omitempty"`
	EvidenceRef   string   `json:"evidence_ref,omitempty"`
	ErrorRate     *float64 `json:"error_rate,omitempty"`
	LatencyMs     *float64 `json:"latency_ms,omitempty"`
	ObservedAt    string   `json:"observed_at"`
	ValidUntil    *string  `json:"valid_until,omitempty"`
}

type config struct {
	managerURL string
	token      string
	tokenFile  string
	input      string
	dryRun     bool
	timeout    time.Duration
	retries    int
	retryDelay time.Duration
	client     *http.Client
	now        func() time.Time
}

func main() {
	if code := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); code != 0 {
		os.Exit(code)
	}
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nexus-hilbert-alert-collector", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfg := config{}
	fs.StringVar(&cfg.managerURL, "manager-url", envOr("NEXUS_HILBERT_URL", ""), "Manager base URL (env NEXUS_HILBERT_URL)")
	fs.StringVar(&cfg.token, "token", envOr("NEXUS_HILBERT_COLLECTOR_TOKEN", ""), "bearer token (prefer -token-file or env NEXUS_HILBERT_COLLECTOR_TOKEN)")
	fs.StringVar(&cfg.tokenFile, "token-file", "", "file containing the bearer token")
	fs.StringVar(&cfg.input, "input", "-", "NDJSON input file, or - for stdin")
	fs.BoolVar(&cfg.dryRun, "dry-run", false, "validate and print payloads without calling Manager")
	fs.DurationVar(&cfg.timeout, "timeout", 10*time.Second, "per-request timeout")
	fs.IntVar(&cfg.retries, "retries", 3, "bounded retries for 429/5xx/network errors")
	fs.DurationVar(&cfg.retryDelay, "retry-delay", 200*time.Millisecond, "base retry delay")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg.now = time.Now
	if cfg.client == nil {
		cfg.client = &http.Client{Timeout: cfg.timeout}
	}
	if err := cfg.prepare(); err != nil {
		fmt.Fprintln(stderr, "collector config error:", err)
		return 2
	}
	var reader io.Reader = stdin
	if cfg.input != "-" {
		f, err := os.Open(cfg.input)
		if err != nil {
			fmt.Fprintln(stderr, "collector open input:", err)
			return 2
		}
		defer f.Close()
		reader = f
	}
	processed, succeeded, failed, err := cfg.process(context.Background(), reader, stdout)
	if err != nil {
		fmt.Fprintln(stderr, "collector error:", err)
		return 1
	}
	fmt.Fprintf(stdout, "processed=%d succeeded=%d failed=%d\n", processed, succeeded, failed)
	if failed > 0 {
		return 1
	}
	return 0
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func (c *config) prepare() error {
	c.managerURL = strings.TrimRight(strings.TrimSpace(c.managerURL), "/")
	if c.tokenFile != "" {
		b, err := os.ReadFile(c.tokenFile)
		if err != nil {
			return fmt.Errorf("read token file: %w", err)
		}
		c.token = strings.TrimSpace(string(b))
	}
	c.token = strings.TrimSpace(c.token)
	if !c.dryRun {
		if c.managerURL == "" {
			return errors.New("manager-url is required (or set NEXUS_HILBERT_URL)")
		}
		if c.token == "" {
			return errors.New("bearer token is required (use -token-file or NEXUS_HILBERT_COLLECTOR_TOKEN)")
		}
		if c.timeout <= 0 {
			return errors.New("timeout must be positive")
		}
	}
	if c.retries < 0 || c.retries > 10 {
		return errors.New("retries must be 0-10")
	}
	if c.retryDelay <= 0 {
		c.retryDelay = time.Millisecond
	}
	return nil
}

func (c *config) process(ctx context.Context, input io.Reader, stdout io.Writer) (processed, succeeded, failed int, err error) {
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 0, 64<<10), maxRecordBytes)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		processed++
		if processed > maxRecords {
			return processed, succeeded, failed, fmt.Errorf("input exceeds %d records", maxRecords)
		}
		rec, err := decodeRecord(line)
		if err != nil {
			failed++
			fmt.Fprintf(stdout, "record %d rejected: %v\n", lineNo, err)
			continue
		}
		body, key, err := buildPayload(rec, c.now().UTC())
		if err != nil {
			failed++
			fmt.Fprintf(stdout, "record %d rejected: %v\n", lineNo, err)
			continue
		}
		if c.dryRun {
			if _, err := stdout.Write(append(body, '\n')); err != nil {
				return processed, succeeded, failed, err
			}
			succeeded++
			continue
		}
		if err := c.submit(ctx, rec.CaseID, key, body); err != nil {
			failed++
			fmt.Fprintf(stdout, "record %d case_id=%d failed: %v\n", lineNo, rec.CaseID, err)
			continue
		}
		succeeded++
	}
	if err := scanner.Err(); err != nil {
		return processed, succeeded, failed, fmt.Errorf("read input: %w", err)
	}
	return processed, succeeded, failed, nil
}

func decodeRecord(line []byte) (record, error) {
	var rec record
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rec); err != nil {
		return rec, fmt.Errorf("invalid JSON: %w", err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return rec, errors.New("each line must contain one JSON object")
	}
	return rec, nil
}

func buildPayload(rec record, now time.Time) ([]byte, string, error) {
	if rec.CaseID == 0 {
		return nil, "", errors.New("case_id is required")
	}
	rec.CheckType = strings.TrimSpace(rec.CheckType)
	rec.Status = strings.ToLower(strings.TrimSpace(rec.Status))
	rec.Target = strings.TrimSpace(rec.Target)
	rec.Source = strings.TrimSpace(rec.Source)
	rec.PolicyVersion = strings.TrimSpace(rec.PolicyVersion)
	rec.Summary = strings.TrimSpace(rec.Summary)
	rec.EvidenceRef = strings.TrimSpace(rec.EvidenceRef)
	switch rec.CheckType {
	case "availability_probe", "critical_transaction", "key_metric":
	default:
		return nil, "", fmt.Errorf("invalid check_type %q", rec.CheckType)
	}
	switch rec.Status {
	case "passed", "failed", "unknown":
	default:
		return nil, "", fmt.Errorf("invalid status %q", rec.Status)
	}
	if len(rec.Target) > 255 || len(rec.Summary) > 500 || len(rec.EvidenceRef) > 255 || len(rec.Source) > 64 {
		return nil, "", errors.New("field exceeds allowed length")
	}
	if rec.ErrorRate != nil && (*rec.ErrorRate < 0 || *rec.ErrorRate > 1) {
		return nil, "", errors.New("error_rate must be between 0 and 1")
	}
	if rec.LatencyMs != nil && *rec.LatencyMs < 0 {
		return nil, "", errors.New("latency_ms must be non-negative")
	}
	if rec.CheckType == "key_metric" && rec.ErrorRate == nil && rec.LatencyMs == nil {
		return nil, "", errors.New("key_metric requires error_rate or latency_ms")
	}
	observed := now
	if strings.TrimSpace(rec.ObservedAt) != "" {
		t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(rec.ObservedAt))
		if err != nil {
			return nil, "", errors.New("observed_at must be RFC3339")
		}
		observed = t.UTC()
	}
	if observed.After(now.Add(time.Minute)) {
		return nil, "", errors.New("observed_at must not be in the future")
	}
	var validUntil *string
	if raw := strings.TrimSpace(rec.ValidUntil); raw != "" {
		t, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return nil, "", errors.New("valid_until must be RFC3339")
		}
		t = t.UTC()
		if !t.After(observed) {
			return nil, "", errors.New("valid_until must be after observed_at")
		}
		formatted := t.Format(time.RFC3339Nano)
		validUntil = &formatted
	}
	if rec.Source == "" {
		rec.Source = "external_probe"
	}
	body := payload{
		CheckType: rec.CheckType, Target: rec.Target, Status: rec.Status,
		Source: rec.Source, PolicyVersion: rec.PolicyVersion, Summary: rec.Summary,
		EvidenceRef: rec.EvidenceRef, ErrorRate: rec.ErrorRate, LatencyMs: rec.LatencyMs,
		ObservedAt: observed.Format(time.RFC3339Nano), ValidUntil: validUntil,
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, "", err
	}
	key := strings.TrimSpace(rec.IdempotencyKey)
	if key == "" {
		sum := sha256.Sum256(append([]byte(fmt.Sprintf("case:%d\n", rec.CaseID)), encoded...))
		key = "alert-collector-" + hex.EncodeToString(sum[:16])
	}
	if len(key) > 128 {
		return nil, "", errors.New("idempotency_key must be <= 128 characters")
	}
	return encoded, key, nil
}

func (c *config) submit(ctx context.Context, caseID uint64, key string, body []byte) error {
	endpoint := fmt.Sprintf("%s%s%d/recovery-checks", c.managerURL, apiPrefix, caseID)
	var lastErr error
	for attempt := 0; attempt <= c.retries; attempt++ {
		if attempt > 0 {
			delay := c.retryDelay
			for i := 1; i < attempt; i++ {
				if delay >= 2*time.Second {
					delay = 2 * time.Second
					break
				}
				delay *= 2
			}
			if delay > 2*time.Second {
				delay = 2 * time.Second
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		reqCtx, cancel := context.WithTimeout(ctx, c.timeout)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			cancel()
			return errors.New("build request")
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Idempotency-Key", key)
		resp, err := c.client.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
			_ = resp.Body.Close()
		}
		cancel()
		if err != nil {
			lastErr = errors.New("request failed")
			continue
		}
		switch {
		case resp.StatusCode >= 200 && resp.StatusCode < 300:
			return nil
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
			lastErr = fmt.Errorf("manager status %d", resp.StatusCode)
			continue
		default:
			return fmt.Errorf("manager status %d", resp.StatusCode)
		}
	}
	if lastErr == nil {
		lastErr = errors.New("request failed")
	}
	return lastErr
}
