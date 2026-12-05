package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecisionsUsesDedicatedUpstreamAndOAuth(t *testing.T) {
	const payload = `{"model":"gpt-6-luna","input":[],"questions":[]}`
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, err := io.ReadAll(r.Body)
		if err != nil || r.URL.Path != "/v1/decisions" || string(body) != payload ||
			r.Header.Get("Authorization") == "Bearer backend" || r.Header.Get("ChatGPT-Account-Id") == "caller" {
			t.Error("Decisions request lost its routing, payload or credential boundary")
		}
		_, _ = io.WriteString(w, `{"answers":[],"usage":{"input_tokens":5,"output_tokens":1}}`)
	}))
	defer upstream.Close()
	s := &Server{Auth: testAuth(t), Token: "backend", decisionsURL: upstream.URL + "/v1/decisions"}
	for _, tc := range []struct {
		path, token, body string
		want              int
	}{
		{"/v1/decisions", "wrong", payload, 401},
		{"/v1/decisions?store=true", "backend", payload, 400},
		{"/v1/decisions", "backend", strings.Replace(payload, "gpt-6-luna", "gpt-6.1-sol", 1), 400},
		{"/v1/decisions", "backend", payload, 200},
	} {
		r := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		r.Header.Set("Authorization", "Bearer "+tc.token)
		r.Header.Set("ChatGPT-Account-Id", "caller")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s returned %d, want %d", tc.path, w.Code, tc.want)
		}
		if w.Code == 200 && !strings.Contains(w.Body.String(), "input_tokens") {
			t.Error("lost provider accounting fields")
		}
	}
	if calls != 1 {
		t.Errorf("Decisions upstream calls = %d, want 1", calls)
	}
}
