// Package allowlist implements a default-deny domain and CIDR allowlist transform.
package allowlist

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"gopkg.in/yaml.v3"

	"github.com/ironsh/iron-proxy/internal/hostmatch"
	"github.com/ironsh/iron-proxy/internal/transform"
)

func init() {
	transform.Register("allowlist", factory)
}

// Allowlist is a default-deny transform that checks request hosts, methods,
// and paths against a set of rules.
type Allowlist struct {
	rules []hostmatch.Rule
	// ruleTexts[i] is the rejection text for rules[i]. It is empty for rules
	// compiled from the flat domains/cidrs forms and for explicit rules
	// without reject_text. Aligned with rules by construction: CompileRules
	// preserves input order.
	ruleTexts []string
	// rejectText is the global rejection text used when the request host is
	// not listed at all. Empty means the default empty-body 403.
	rejectText string
	warn       bool
}

type allowlistRuleConfig struct {
	Host    string   `yaml:"host,omitempty"`
	CIDR    string   `yaml:"cidr,omitempty"`
	Methods []string `yaml:"methods,omitempty"`
	Paths   []string `yaml:"paths,omitempty"`
	// RejectText is served in the 403 body when the host matches this rule
	// but the method/path do not.
	RejectText string `yaml:"reject_text,omitempty"`
}

type allowlistConfig struct {
	Domains []string              `yaml:"domains"`
	CIDRs   []string              `yaml:"cidrs"`
	Rules   []allowlistRuleConfig `yaml:"rules"`
	// RejectText is served in the 403 body when the request host matches no
	// configured rule host at all.
	RejectText string `yaml:"reject_text"`
	Warn       bool   `yaml:"warn"`
}

func factory(cfg yaml.Node, _ *slog.Logger) (transform.Transformer, error) {
	var c allowlistConfig
	if err := cfg.Decode(&c); err != nil {
		return nil, fmt.Errorf("parsing allowlist config: %w", err)
	}
	return newFromConfig(c)
}

func newFromConfig(cfg allowlistConfig) (*Allowlist, error) {
	var rules []hostmatch.Rule
	var texts []string

	// Flat domains → rules with no method/path restrictions.
	for _, d := range cfg.Domains {
		m, err := hostmatch.New([]string{d}, nil)
		if err != nil {
			return nil, err
		}
		rules = append(rules, hostmatch.Rule{Matcher: m})
		texts = append(texts, "")
	}

	// Flat CIDRs → rules with no method/path restrictions.
	for _, c := range cfg.CIDRs {
		m, err := hostmatch.New(nil, []string{c})
		if err != nil {
			return nil, err
		}
		rules = append(rules, hostmatch.Rule{Matcher: m})
		texts = append(texts, "")
	}

	// Explicit rules with optional method/path restrictions.
	base := make([]hostmatch.RuleConfig, len(cfg.Rules))
	for i, r := range cfg.Rules {
		base[i] = hostmatch.RuleConfig{Host: r.Host, CIDR: r.CIDR, Methods: r.Methods, Paths: r.Paths}
	}
	compiled, err := hostmatch.CompileRules(base, "allowlist")
	if err != nil {
		return nil, err
	}
	rules = append(rules, compiled...)
	for _, r := range cfg.Rules {
		texts = append(texts, r.RejectText)
	}

	return &Allowlist{rules: rules, ruleTexts: texts, rejectText: cfg.RejectText, warn: cfg.Warn}, nil
}

// New creates an Allowlist from domain globs and CIDR strings.
// All methods and paths are allowed. This is the backwards-compatible constructor.
func New(domains []string, cidrs []string) (*Allowlist, error) {
	return newFromConfig(allowlistConfig{Domains: domains, CIDRs: cidrs})
}

func (a *Allowlist) Name() string { return "allowlist" }

func (a *Allowlist) TransformRequest(_ context.Context, tctx *transform.TransformContext, req *http.Request) (*transform.TransformResult, error) {
	if hostmatch.MatchAnyRule(a.rules, req) {
		return &transform.TransformResult{Action: transform.ActionContinue}, nil
	}
	if a.warn {
		tctx.Annotate("action", "warn")
		return &transform.TransformResult{Action: transform.ActionContinue}, nil
	}
	return &transform.TransformResult{Action: transform.ActionReject, Response: a.rejectResponse(req)}, nil
}

// rejectResponse builds the 403 body for a request that matched no rule. The
// global text applies when the host is not listed at all; the per-rule text
// applies when the host is listed but the method/path did not match. Texts
// come from configuration only — request data is never reflected. An empty
// text returns nil so the pipeline falls back to the default empty-body 403.
func (a *Allowlist) rejectResponse(req *http.Request) *http.Response {
	text := a.rejectText
	host := hostmatch.StripPort(req.Host)
	for i, r := range a.rules {
		if r.Matcher.Matches(host) {
			// Host is listed: this can only be a restricted rule (a
			// host-only rule would have fully matched and allowed the
			// request), so use its rejection text.
			text = a.ruleTexts[i]
			break
		}
	}
	if text == "" {
		return nil
	}
	return transform.ForbiddenTextResponse(req, text)
}

func (a *Allowlist) TransformResponse(_ context.Context, _ *transform.TransformContext, _ *http.Request, _ *http.Response) (*transform.TransformResult, error) {
	return &transform.TransformResult{Action: transform.ActionContinue}, nil
}
