package alertbinding

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// TestSendResult is one delivery result returned by Morse for a test send.
// Morse uses either notify_status for delivered rows or status/reason for
// skipped rows (for example a disabled or missing binding).
type TestSendResult struct {
	AlertID        string `json:"alert_id,omitempty"`
	FormInstanceID string `json:"form_instance_id,omitempty"`
	NotifyStatus   string `json:"notify_status,omitempty"`
	BindingKey     string `json:"binding_key,omitempty"`
	BindingVersion int    `json:"binding_version,omitempty"`
	Status         string `json:"status,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

// TestSendOutput is the admin API response for a page-level test send.
type TestSendOutput struct {
	BindingKey     string           `json:"binding_key"`
	BindingVersion int              `json:"binding_version"`
	Results        []TestSendResult `json:"results"`
}

// TestSend delivers a marked test alert through the published binding via
// Morse. It never uses or mutates the draft definition.
func (u *Usecase) TestSend(ctx context.Context, key string, payload json.RawMessage) (*TestSendOutput, error) {
	row, err := u.repo.GetBinding(ctx, key)
	if err != nil {
		return nil, err
	}
	if row.ActiveVersion <= 0 {
		return nil, fmt.Errorf("%w: binding %q has no published version", errs.ErrConflict, key)
	}
	testPayload, err := buildTestSendPayload(payload, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	if u.forwarder == nil {
		return nil, ErrMorseNotConfigured
	}
	raw, err := u.forwarder.TestSend(ctx, key, testPayload)
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Status  string          `json:"status"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("%w: invalid morse response: %v", ErrMorseUpstream, err)
	}
	if envelope.Status != "" && !strings.EqualFold(strings.TrimSpace(envelope.Status), "success") {
		msg := strings.TrimSpace(envelope.Message)
		if msg == "" {
			msg = "morse rejected test send"
		}
		return nil, fmt.Errorf("%w: %s", ErrMorseUpstream, msg)
	}
	out := &TestSendOutput{BindingKey: key, BindingVersion: row.ActiveVersion, Results: []TestSendResult{}}
	data := bytes.TrimSpace(envelope.Data)
	if len(data) > 0 && !bytes.Equal(data, []byte("null")) {
		if err := json.Unmarshal(data, &out.Results); err != nil {
			return nil, fmt.Errorf("%w: decode morse test send results: %v", ErrMorseUpstream, err)
		}
		if out.Results == nil {
			out.Results = []TestSendResult{}
		}
	}
	return out, nil
}

// buildTestSendPayload rewrites an Alertmanager sample into a test alert that
// cannot be skipped by Morse idempotency and is identifiable in Yida.
func buildTestSendPayload(raw json.RawMessage, now time.Time) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("%w: payload is required", errs.ErrInvalid)
	}
	if trimmed[0] != '{' {
		return nil, fmt.Errorf("%w: payload must be a JSON object", errs.ErrInvalid)
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &envelope); err != nil {
		return nil, fmt.Errorf("%w: invalid payload: %v", errs.ErrInvalid, err)
	}
	if envelope == nil {
		return nil, fmt.Errorf("%w: payload must be a JSON object", errs.ErrInvalid)
	}
	rawAlerts, ok := envelope["alerts"]
	if !ok {
		return nil, fmt.Errorf("%w: payload must contain alerts", errs.ErrInvalid)
	}
	var alertDocs []json.RawMessage
	if err := json.Unmarshal(rawAlerts, &alertDocs); err != nil {
		return nil, fmt.Errorf("%w: alerts must be an array", errs.ErrInvalid)
	}
	if len(alertDocs) == 0 {
		return nil, fmt.Errorf("%w: payload must contain at least one alert", errs.ErrInvalid)
	}
	processed := make([]json.RawMessage, 0, len(alertDocs))
	for i, rawAlert := range alertDocs {
		alertTrimmed := bytes.TrimSpace(rawAlert)
		if len(alertTrimmed) == 0 || alertTrimmed[0] != '{' {
			return nil, fmt.Errorf("%w: alerts[%d] must be an object", errs.ErrInvalid, i)
		}
		var alert map[string]json.RawMessage
		if err := json.Unmarshal(alertTrimmed, &alert); err != nil {
			return nil, fmt.Errorf("%w: invalid alerts[%d]: %v", errs.ErrInvalid, i, err)
		}
		if alert == nil {
			return nil, fmt.Errorf("%w: alerts[%d] must be an object", errs.ErrInvalid, i)
		}
		fingerprint, err := newTestFingerprint()
		if err != nil {
			return nil, err
		}
		alert["fingerprint"] = rawJSONString(fingerprint)
		alert["startsAt"] = rawJSONString(now.UTC().Format(time.RFC3339Nano))
		alert["endsAt"] = rawJSONString(sampleEndsAtSentinel)
		alert["status"] = rawJSONString("firing")

		annotations := map[string]json.RawMessage{}
		if rawAnnotations, ok := alert["annotations"]; ok {
			annTrimmed := bytes.TrimSpace(rawAnnotations)
			if len(annTrimmed) > 0 && !bytes.Equal(annTrimmed, []byte("null")) {
				if err := json.Unmarshal(annTrimmed, &annotations); err != nil {
					return nil, fmt.Errorf("%w: alerts[%d].annotations must be an object", errs.ErrInvalid, i)
				}
			}
		}
		title := "告警表单映射测试"
		if rawTitle, ok := annotations["title"]; ok {
			var existing string
			if json.Unmarshal(rawTitle, &existing) == nil && strings.TrimSpace(existing) != "" {
				title = strings.TrimSpace(existing)
			}
		}
		if !strings.HasPrefix(title, "[测试]") {
			title = "[测试] " + title
		}
		annotations["title"] = rawJSONString(title)
		encodedAnnotations, err := json.Marshal(annotations)
		if err != nil {
			return nil, fmt.Errorf("%w: encode alerts[%d].annotations: %v", errs.ErrInvalid, i, err)
		}
		alert["annotations"] = encodedAnnotations
		encodedAlert, err := json.Marshal(alert)
		if err != nil {
			return nil, fmt.Errorf("%w: encode alerts[%d]: %v", errs.ErrInvalid, i, err)
		}
		processed = append(processed, encodedAlert)
	}
	encodedAlerts, err := json.Marshal(processed)
	if err != nil {
		return nil, fmt.Errorf("%w: encode alerts: %v", errs.ErrInvalid, err)
	}
	envelope["alerts"] = encodedAlerts
	envelope["status"] = rawJSONString("firing")
	out, err := json.Marshal(envelope)
	if err != nil {
		return nil, fmt.Errorf("%w: encode payload: %v", errs.ErrInvalid, err)
	}
	return out, nil
}

func newTestFingerprint() (string, error) {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("generate test fingerprint: %w", err)
	}
	return hex.EncodeToString(buf[:]), nil
}

// rawJSONString marshals a string; json.Marshal of a string cannot fail.
func rawJSONString(value string) json.RawMessage {
	encoded, _ := json.Marshal(value)
	return encoded
}
