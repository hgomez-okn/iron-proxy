package allowlist

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/ironsh/iron-proxy/internal/hostmatch"
	"github.com/ironsh/iron-proxy/internal/transform"
)

func result(t *testing.T, a *Allowlist, host string) *transform.TransformResult {
	t.Helper()
	req := httptest.NewRequest("GET", "http://"+host+"/", nil)
	req.Host = host
	res, err := a.TransformRequest(context.Background(), &transform.TransformContext{}, req)
	require.NoError(t, err)
	return res
}

func resultWithMethodAndPath(t *testing.T, a *Allowlist, host, method, path string) *transform.TransformResult {
	t.Helper()
	req := httptest.NewRequest(method, "http://"+host+path, nil)
	req.Host = host
	res, err := a.TransformRequest(context.Background(), &transform.TransformContext{}, req)
	require.NoError(t, err)
	return res
}

// --- Existing tests (backwards compat via New) ---

func TestAllowlist_ExactDomainMatch(t *testing.T) {
	a, err := New([]string{"api.openai.com"}, nil)
	require.NoError(t, err)

	require.Equal(t, transform.ActionContinue, result(t, a, "api.openai.com").Action)
	require.Equal(t, transform.ActionReject, result(t, a, "evil.com").Action)
}

func TestAllowlist_WildcardDomain(t *testing.T) {
	a, err := New([]string{"*.anthropic.com"}, nil)
	require.NoError(t, err)

	require.Equal(t, transform.ActionContinue, result(t, a, "api.anthropic.com").Action)
	require.Equal(t, transform.ActionContinue, result(t, a, "docs.api.anthropic.com").Action)
	require.Equal(t, transform.ActionContinue, result(t, a, "anthropic.com").Action)
	require.Equal(t, transform.ActionReject, result(t, a, "notanthropic.com").Action)
}

func TestAllowlist_HostWithPort(t *testing.T) {
	a, err := New([]string{"api.openai.com"}, nil)
	require.NoError(t, err)

	require.Equal(t, transform.ActionContinue, result(t, a, "api.openai.com:443").Action)
	require.Equal(t, transform.ActionReject, result(t, a, "evil.com:443").Action)
}

func TestAllowlist_CIDRMatchesLiteralIP(t *testing.T) {
	a, err := New(nil, []string{"10.0.0.0/8"})
	require.NoError(t, err)

	require.Equal(t, transform.ActionContinue, result(t, a, "10.0.1.5").Action)
	require.Equal(t, transform.ActionContinue, result(t, a, "10.0.1.5:8080").Action)
	require.Equal(t, transform.ActionReject, result(t, a, "8.8.8.8").Action)
}

func TestAllowlist_CIDRDoesNotResolveHostnames(t *testing.T) {
	// Hostnames are never resolved to check against CIDRs — only literal IPs match.
	a, err := New(nil, []string{"10.0.0.0/8"})
	require.NoError(t, err)

	require.Equal(t, transform.ActionReject, result(t, a, "internal.service").Action)
}

func TestAllowlist_MultipleCIDRs(t *testing.T) {
	a, err := New(nil, []string{"10.0.0.0/8", "172.16.0.0/12"})
	require.NoError(t, err)

	require.Equal(t, transform.ActionContinue, result(t, a, "10.0.0.1").Action)
	require.Equal(t, transform.ActionContinue, result(t, a, "172.16.0.1").Action)
	require.Equal(t, transform.ActionReject, result(t, a, "8.8.8.8").Action)
}

func TestAllowlist_DomainAndCIDRTogether(t *testing.T) {
	a, err := New([]string{"allowed.com"}, []string{"10.0.0.0/8"})
	require.NoError(t, err)

	require.Equal(t, transform.ActionContinue, result(t, a, "allowed.com").Action)
	require.Equal(t, transform.ActionContinue, result(t, a, "10.0.1.5").Action)
	require.Equal(t, transform.ActionReject, result(t, a, "evil.com").Action)
}

func TestAllowlist_EmptyAllowlistDeniesAll(t *testing.T) {
	a, err := New(nil, nil)
	require.NoError(t, err)

	require.Equal(t, transform.ActionReject, result(t, a, "anything.com").Action)
}

func TestAllowlist_MultipleDomains(t *testing.T) {
	a, err := New([]string{"a.com", "b.com", "*.c.com"}, nil)
	require.NoError(t, err)

	require.Equal(t, transform.ActionContinue, result(t, a, "a.com").Action)
	require.Equal(t, transform.ActionContinue, result(t, a, "b.com").Action)
	require.Equal(t, transform.ActionContinue, result(t, a, "sub.c.com").Action)
	require.Equal(t, transform.ActionReject, result(t, a, "d.com").Action)
}

func TestAllowlist_InvalidCIDR(t *testing.T) {
	_, err := New(nil, []string{"not-a-cidr"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "parsing CIDR")
}

func TestAllowlist_ResponseIsNoop(t *testing.T) {
	a, err := New(nil, nil)
	require.NoError(t, err)

	req := httptest.NewRequest("GET", "http://example.com/", nil)
	resp := &http.Response{StatusCode: http.StatusOK}
	res, err := a.TransformResponse(context.Background(), &transform.TransformContext{}, req, resp)
	require.NoError(t, err)
	require.Equal(t, transform.ActionContinue, res.Action)
}

func TestAllowlist_Name(t *testing.T) {
	a, err := New(nil, nil)
	require.NoError(t, err)
	require.Equal(t, "allowlist", a.Name())
}

// --- Method matching tests ---

func TestAllowlist_MethodAllowed(t *testing.T) {
	a, err := newFromConfig(allowlistConfig{
		Rules: []allowlistRuleConfig{{
			Host:    "api.openai.com",
			Methods: []string{"GET", "POST"},
		}},
	})
	require.NoError(t, err)

	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "api.openai.com", "GET", "/").Action)
	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "api.openai.com", "POST", "/").Action)
	require.Equal(t, transform.ActionReject, resultWithMethodAndPath(t, a, "api.openai.com", "DELETE", "/").Action)
}

func TestAllowlist_MethodsCaseInsensitive(t *testing.T) {
	a, err := newFromConfig(allowlistConfig{
		Rules: []allowlistRuleConfig{{
			Host:    "api.openai.com",
			Methods: []string{"post"},
		}},
	})
	require.NoError(t, err)

	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "api.openai.com", "POST", "/").Action)
}

func TestAllowlist_NoMethodsAllowsAll(t *testing.T) {
	a, err := newFromConfig(allowlistConfig{
		Rules: []allowlistRuleConfig{{
			Host: "api.openai.com",
		}},
	})
	require.NoError(t, err)

	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "api.openai.com", "GET", "/").Action)
	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "api.openai.com", "POST", "/").Action)
	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "api.openai.com", "DELETE", "/").Action)
}

// --- Path matching tests ---

func TestAllowlist_PathGlob(t *testing.T) {
	a, err := newFromConfig(allowlistConfig{
		Rules: []allowlistRuleConfig{{
			Host:  "api.openai.com",
			Paths: []string{"/v1/*"},
		}},
	})
	require.NoError(t, err)

	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "api.openai.com", "GET", "/v1/models").Action)
	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "api.openai.com", "GET", "/v1/chat/completions").Action)
	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "api.openai.com", "GET", "/v1").Action)
	require.Equal(t, transform.ActionReject, resultWithMethodAndPath(t, a, "api.openai.com", "GET", "/v2/models").Action)
	require.Equal(t, transform.ActionReject, resultWithMethodAndPath(t, a, "api.openai.com", "GET", "/").Action)
}

func TestAllowlist_PathExact(t *testing.T) {
	a, err := newFromConfig(allowlistConfig{
		Rules: []allowlistRuleConfig{{
			Host:  "api.openai.com",
			Paths: []string{"/health"},
		}},
	})
	require.NoError(t, err)

	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "api.openai.com", "GET", "/health").Action)
	require.Equal(t, transform.ActionReject, resultWithMethodAndPath(t, a, "api.openai.com", "GET", "/health/deep").Action)
	require.Equal(t, transform.ActionReject, resultWithMethodAndPath(t, a, "api.openai.com", "GET", "/other").Action)
}

func TestAllowlist_NoPathsAllowsAll(t *testing.T) {
	a, err := newFromConfig(allowlistConfig{
		Rules: []allowlistRuleConfig{{
			Host: "api.openai.com",
		}},
	})
	require.NoError(t, err)

	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "api.openai.com", "GET", "/anything").Action)
	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "api.openai.com", "GET", "/v1/models").Action)
}

func TestAllowlist_MultiplePaths(t *testing.T) {
	a, err := newFromConfig(allowlistConfig{
		Rules: []allowlistRuleConfig{{
			Host:  "api.openai.com",
			Paths: []string{"/v1/chat", "/v1/models"},
		}},
	})
	require.NoError(t, err)

	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "api.openai.com", "GET", "/v1/chat").Action)
	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "api.openai.com", "GET", "/v1/models").Action)
	require.Equal(t, transform.ActionReject, resultWithMethodAndPath(t, a, "api.openai.com", "GET", "/v1/other").Action)
}

// --- Combined tests ---

func TestAllowlist_HostMethodPathCombined(t *testing.T) {
	a, err := newFromConfig(allowlistConfig{
		Rules: []allowlistRuleConfig{{
			Host:    "api.openai.com",
			Methods: []string{"POST"},
			Paths:   []string{"/v1/*"},
		}},
	})
	require.NoError(t, err)

	// All three match
	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "api.openai.com", "POST", "/v1/chat").Action)
	// Wrong method
	require.Equal(t, transform.ActionReject, resultWithMethodAndPath(t, a, "api.openai.com", "GET", "/v1/chat").Action)
	// Wrong path
	require.Equal(t, transform.ActionReject, resultWithMethodAndPath(t, a, "api.openai.com", "POST", "/v2/chat").Action)
	// Wrong host
	require.Equal(t, transform.ActionReject, resultWithMethodAndPath(t, a, "evil.com", "POST", "/v1/chat").Action)
}

func TestAllowlist_MultiRuleSecondMatches(t *testing.T) {
	a, err := newFromConfig(allowlistConfig{
		Rules: []allowlistRuleConfig{
			{Host: "api.openai.com", Methods: []string{"POST"}},
			{Host: "api.anthropic.com", Methods: []string{"GET"}},
		},
	})
	require.NoError(t, err)

	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "api.anthropic.com", "GET", "/").Action)
	require.Equal(t, transform.ActionReject, resultWithMethodAndPath(t, a, "api.anthropic.com", "POST", "/").Action)
}

func TestAllowlist_FlatDomainsAndRulesMixed(t *testing.T) {
	a, err := newFromConfig(allowlistConfig{
		Domains: []string{"open.com"},
		Rules: []allowlistRuleConfig{{
			Host:    "restricted.com",
			Methods: []string{"GET"},
		}},
	})
	require.NoError(t, err)

	// Flat domain: all methods allowed
	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "open.com", "DELETE", "/anything").Action)
	// Rule: only GET
	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "restricted.com", "GET", "/").Action)
	require.Equal(t, transform.ActionReject, resultWithMethodAndPath(t, a, "restricted.com", "POST", "/").Action)
}

func TestAllowlist_RuleWithCIDR(t *testing.T) {
	a, err := newFromConfig(allowlistConfig{
		Rules: []allowlistRuleConfig{{
			CIDR:    "10.0.0.0/8",
			Methods: []string{"GET"},
		}},
	})
	require.NoError(t, err)

	require.Equal(t, transform.ActionContinue, resultWithMethodAndPath(t, a, "10.0.1.5", "GET", "/").Action)
	require.Equal(t, transform.ActionReject, resultWithMethodAndPath(t, a, "10.0.1.5", "POST", "/").Action)
	require.Equal(t, transform.ActionReject, resultWithMethodAndPath(t, a, "internal.service", "GET", "/").Action)
}

// --- Warn mode tests ---

func TestAllowlist_WarnModeAllowsBlockedRequests(t *testing.T) {
	a, err := newFromConfig(allowlistConfig{
		Domains: []string{"api.openai.com"},
		Warn:    true,
	})
	require.NoError(t, err)

	// Allowed request: no annotation
	tctx := &transform.TransformContext{}
	req := httptest.NewRequest("GET", "http://api.openai.com/", nil)
	req.Host = "api.openai.com"
	res, err := a.TransformRequest(context.Background(), tctx, req)
	require.NoError(t, err)
	require.Equal(t, transform.ActionContinue, res.Action)
	require.Nil(t, tctx.DrainAnnotations())

	// Blocked request in warn mode: continues with annotation
	tctx2 := &transform.TransformContext{}
	req2 := httptest.NewRequest("GET", "http://evil.com/", nil)
	req2.Host = "evil.com"
	res2, err := a.TransformRequest(context.Background(), tctx2, req2)
	require.NoError(t, err)
	require.Equal(t, transform.ActionContinue, res2.Action)
	annotations := tctx2.DrainAnnotations()
	require.Equal(t, "warn", annotations["action"])
}

func TestAllowlist_WarnFalseStillRejects(t *testing.T) {
	a, err := newFromConfig(allowlistConfig{
		Domains: []string{"api.openai.com"},
		Warn:    false,
	})
	require.NoError(t, err)

	require.Equal(t, transform.ActionReject, result(t, a, "evil.com").Action)
}

func TestAllowlist_WarnModeWithRules(t *testing.T) {
	a, err := newFromConfig(allowlistConfig{
		Rules: []allowlistRuleConfig{{
			Host:    "api.openai.com",
			Methods: []string{"GET"},
		}},
		Warn: true,
	})
	require.NoError(t, err)

	// Wrong method in warn mode: continues with annotation
	tctx := &transform.TransformContext{}
	req := httptest.NewRequest("POST", "http://api.openai.com/", nil)
	req.Host = "api.openai.com"
	res, err := a.TransformRequest(context.Background(), tctx, req)
	require.NoError(t, err)
	require.Equal(t, transform.ActionContinue, res.Action)
	annotations := tctx.DrainAnnotations()
	require.Equal(t, "warn", annotations["action"])

	// Wrong host in warn mode: continues with annotation
	tctx2 := &transform.TransformContext{}
	req2 := httptest.NewRequest("GET", "http://evil.com/", nil)
	req2.Host = "evil.com"
	res2, err := a.TransformRequest(context.Background(), tctx2, req2)
	require.NoError(t, err)
	require.Equal(t, transform.ActionContinue, res2.Action)
	annotations2 := tctx2.DrainAnnotations()
	require.Equal(t, "warn", annotations2["action"])
}

// --- Validation tests ---

func TestAllowlist_RuleBothHostAndCIDR(t *testing.T) {
	_, err := newFromConfig(allowlistConfig{
		Rules: []allowlistRuleConfig{{Host: "a.com", CIDR: "10.0.0.0/8"}},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "mutually exclusive")
}

func TestAllowlist_RuleNeitherHostNorCIDR(t *testing.T) {
	_, err := newFromConfig(allowlistConfig{
		Rules: []allowlistRuleConfig{{Methods: []string{"GET"}}},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "one of host or cidr is required")
}

func TestAllowlist_RuleInvalidPath(t *testing.T) {
	_, err := newFromConfig(allowlistConfig{
		Rules: []allowlistRuleConfig{{Host: "a.com", Paths: []string{"no-leading-slash"}}},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "must start with /")
}

// --- Rejection text tests ---

// rejectBody reads the body of a rejection response produced by a transform
// and asserts the response shape (403 text/plain nosniff).
func rejectBody(t *testing.T, a *Allowlist, host, method, path string) (string, bool) {
	t.Helper()
	req := httptest.NewRequest(method, "http://"+host+path, nil)
	req.Host = host
	res, err := a.TransformRequest(context.Background(), &transform.TransformContext{}, req)
	require.NoError(t, err)
	if res.Response == nil {
		return "", false
	}
	require.Equal(t, transform.ActionReject, res.Action)
	require.Equal(t, http.StatusForbidden, res.Response.StatusCode)
	require.Equal(t, "text/plain", res.Response.Header.Get("Content-Type"))
	require.Equal(t, "nosniff", res.Response.Header.Get("X-Content-Type-Options"))
	body, err := io.ReadAll(res.Response.Body)
	require.NoError(t, err)
	return string(body), true
}

func TestAllowlist_RejectText(t *testing.T) {
	tests := []struct {
		name     string
		cfg      allowlistConfig
		host     string
		method   string
		path     string
		wantBody string
		wantText bool // whether a non-nil Response is expected
	}{
		{
			name: "unlisted host uses global text",
			cfg: allowlistConfig{
				Rules:      []allowlistRuleConfig{{Host: "api.openai.com", Methods: []string{"POST"}}},
				RejectText: "destination non autorisee",
			},
			host:     "evil.com",
			method:   "GET",
			path:     "/",
			wantBody: "destination non autorisee",
			wantText: true,
		},
		{
			name: "unlisted host without text keeps empty body",
			cfg: allowlistConfig{
				Rules: []allowlistRuleConfig{{Host: "api.openai.com"}},
			},
			host:     "evil.com",
			method:   "GET",
			path:     "/",
			wantBody: "",
			wantText: false,
		},
		{
			name: "listed host method violation uses rule text",
			cfg: allowlistConfig{
				Rules: []allowlistRuleConfig{{
					Host:       "api.openai.com",
					Methods:    []string{"POST"},
					RejectText: "POST uniquement",
				}},
				RejectText: "destination non autorisee",
			},
			host:     "api.openai.com",
			method:   "GET",
			path:     "/",
			wantBody: "POST uniquement",
			wantText: true,
		},
		{
			name: "listed host path violation uses rule text",
			cfg: allowlistConfig{
				Rules: []allowlistRuleConfig{{
					Host:       "api.openai.com",
					Paths:      []string{"/v1/*"},
					RejectText: "chemin non autorise",
				}},
			},
			host:     "api.openai.com",
			method:   "GET",
			path:     "/v2/models",
			wantBody: "chemin non autorise",
			wantText: true,
		},
		{
			name: "listed host without rule text keeps empty body",
			cfg: allowlistConfig{
				Rules: []allowlistRuleConfig{{
					Host:    "api.openai.com",
					Methods: []string{"POST"},
				}},
				RejectText: "destination non autorisee",
			},
			host:     "api.openai.com",
			method:   "GET",
			path:     "/",
			wantBody: "",
			wantText: false,
		},
		{
			name: "first rule whose host matches supplies the text",
			cfg: allowlistConfig{
				Rules: []allowlistRuleConfig{
					{Host: "api.openai.com", Methods: []string{"PUT"}, RejectText: "premiere regle"},
					{Host: "api.openai.com", Methods: []string{"POST"}, RejectText: "seconde regle"},
				},
			},
			host:     "api.openai.com",
			method:   "GET",
			path:     "/",
			wantBody: "premiere regle",
			wantText: true,
		},
		{
			name: "flat domain form with global text",
			cfg: allowlistConfig{
				Domains:    []string{"api.openai.com"},
				RejectText: "destination non autorisee",
			},
			host:     "evil.com",
			method:   "GET",
			path:     "/",
			wantBody: "destination non autorisee",
			wantText: true,
		},
		{
			name: "cidr form with global text",
			cfg: allowlistConfig{
				CIDRs:      []string{"10.0.0.0/8"},
				RejectText: "destination non autorisee",
			},
			host:     "8.8.8.8",
			method:   "GET",
			path:     "/",
			wantBody: "destination non autorisee",
			wantText: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, err := newFromConfig(tt.cfg)
			require.NoError(t, err)
			body, hasText := rejectBody(t, a, tt.host, tt.method, tt.path)
			require.Equal(t, tt.wantText, hasText)
			require.Equal(t, tt.wantBody, body)
		})
	}
}

func TestAllowlist_RejectTextRuleMatchStillAllows(t *testing.T) {
	a, err := newFromConfig(allowlistConfig{
		Rules: []allowlistRuleConfig{{
			Host:       "api.openai.com",
			Methods:    []string{"POST"},
			RejectText: "POST uniquement",
		}},
		RejectText: "destination non autorisee",
	})
	require.NoError(t, err)

	// Matching requests never see a rejection response.
	res := resultWithMethodAndPath(t, a, "api.openai.com", "POST", "/v1/chat")
	require.Equal(t, transform.ActionContinue, res.Action)
	require.Nil(t, res.Response)
}

func TestAllowlist_RejectTextWarnModeAllows(t *testing.T) {
	a, err := newFromConfig(allowlistConfig{
		Rules:      []allowlistRuleConfig{{Host: "api.openai.com", Methods: []string{"POST"}, RejectText: "POST uniquement"}},
		RejectText: "destination non autorisee",
		Warn:       true,
	})
	require.NoError(t, err)

	for _, host := range []string{"evil.com", "api.openai.com"} {
		tctx := &transform.TransformContext{}
		req := httptest.NewRequest("GET", "http://"+host+"/", nil)
		req.Host = host
		res, err := a.TransformRequest(context.Background(), tctx, req)
		require.NoError(t, err)
		require.Equal(t, transform.ActionContinue, res.Action)
		require.Nil(t, res.Response)
		require.Equal(t, "warn", tctx.DrainAnnotations()["action"])
	}
}

func TestAllowlist_FactoryDecodesRejectText(t *testing.T) {
	cfgYAML := `
reject_text: "global text"
rules:
  - host: api.openai.com
    methods: [POST]
    reject_text: "rule text"
`
	var node yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(cfgYAML), &node))
	require.Len(t, node.Content, 1)

	tr, err := factory(*node.Content[0], slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	a, ok := tr.(*Allowlist)
	require.True(t, ok)

	// Unlisted host → global text.
	body, hasText := rejectBody(t, a, "evil.com", "GET", "/")
	require.True(t, hasText)
	require.Equal(t, "global text", body)

	// Listed host, rule violated → rule text.
	body, hasText = rejectBody(t, a, "api.openai.com", "GET", "/")
	require.True(t, hasText)
	require.Equal(t, "rule text", body)

	// Listed host, rule satisfied → allowed.
	res := resultWithMethodAndPath(t, a, "api.openai.com", "POST", "/v1/chat")
	require.Equal(t, transform.ActionContinue, res.Action)
	require.Nil(t, res.Response)
}

// --- matchPath unit tests ---

func TestMatchPath(t *testing.T) {
	tests := []struct {
		pattern string
		path    string
		want    bool
	}{
		{"/v1/*", "/v1/models", true},
		{"/v1/*", "/v1/chat/completions", true},
		{"/v1/*", "/v1", true},
		{"/v1/*", "/v2/models", false},
		{"/v1/*", "/", false},
		{"/health", "/health", true},
		{"/health", "/health/deep", false},
		{"/health", "/other", false},
		{"/*", "/anything", true},
		{"/*", "/", true},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s_%s", tt.pattern, tt.path), func(t *testing.T) {
			require.Equal(t, tt.want, hostmatch.MatchPath(tt.pattern, tt.path))
		})
	}
}
