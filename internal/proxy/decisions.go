package proxy

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

const decisionsModel = "gpt-6-luna"
const decisionsURL = "https://api.openai.com/v1/decisions"
const decisionsBodyLimit = 256 << 10

// Decisions has its own upstream and JSON contract. In particular it must not
// enter the Responses translator or receive caller-supplied identity headers.
func (s *Server) serveDecisions(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		writeError(w, 400, "invalid_request_error", "Query parameters are unsupported")
		return
	}
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(time.Now().Add(10 * time.Second))
	body, err := io.ReadAll(io.LimitReader(r.Body, decisionsBodyLimit+1))
	_ = controller.SetReadDeadline(time.Time{})
	if len(body) > decisionsBodyLimit {
		writeError(w, 413, "invalid_request_error", "Decisions request exceeds its body limit")
		return
	}
	var request struct {
		Model string `json:"model"`
	}
	if err != nil || json.Unmarshal(body, &request) != nil || request.Model != decisionsModel {
		writeError(w, 400, "invalid_request_error", "Decisions requires gpt-6-luna and a valid request")
		return
	}
	credentials, err := s.Auth.Current(r.Context())
	if err != nil {
		writeError(w, 503, "authentication_error", "OAuth credentials unavailable")
		return
	}
	target := decisionsURL
	if s.decisionsURL != "" {
		target = s.decisionsURL
	}
	upstream, err := http.NewRequestWithContext(r.Context(), http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		writeError(w, 502, "upstream_error", "Decisions request unavailable")
		return
	}
	upstream.Header.Set("Authorization", "Bearer "+credentials.AccessToken)
	upstream.Header.Set("ChatGPT-Account-Id", credentials.AccountID)
	upstream.Header.Set("Content-Type", "application/json")
	resp, err := s.httpClient().Do(upstream)
	if err != nil {
		writeError(w, 502, "upstream_error", "Decisions request failed")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		copyUpstreamHeaders(w.Header(), resp.Header)
		status := resp.StatusCode
		if status < 400 || status > 599 {
			status = 502
		}
		writeError(w, status, "upstream_error", "Decisions returned an error")
		return
	}
	result, err := io.ReadAll(io.LimitReader(resp.Body, decisionsBodyLimit+1))
	if err != nil || len(result) > decisionsBodyLimit || !json.Valid(result) {
		writeError(w, 502, "upstream_error", "Invalid Decisions response")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(result)
}
