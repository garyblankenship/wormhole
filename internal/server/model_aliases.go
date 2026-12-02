package server

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

var aliasNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

// parseModelAliases resolves configuration once. Targets are concrete and the
// model component may itself contain slashes (for example an OpenRouter ID).
func parseModelAliases(definitions, providers []string) (map[string]resolvedModelRoute, error) {
	if len(definitions) == 0 {
		return nil, nil
	}
	aliases := make(map[string]resolvedModelRoute, len(definitions))
	for _, definition := range definitions {
		name, target, hasTarget := strings.Cut(definition, "=")
		provider, model, qualified := strings.Cut(target, "/")
		if !hasTarget || !aliasNamePattern.MatchString(name) || !qualified || provider == "" || model == "" {
			return nil, fmt.Errorf("invalid --model-alias: expected NAME=PROVIDER/MODEL with an unqualified alias name")
		}
		if strings.Contains(model, "=") || strings.HasPrefix(model, "/") || strings.IndexFunc(model, func(r rune) bool {
			return unicode.IsSpace(r) || unicode.IsControl(r)
		}) >= 0 {
			return nil, fmt.Errorf("invalid target model for alias %q", name)
		}
		if _, exists := aliases[name]; exists {
			return nil, fmt.Errorf("duplicate model alias %q", name)
		}
		if knownProviderSet[name] || providerConfigured(name, providers) {
			return nil, fmt.Errorf("model alias %q is a reserved provider name", name)
		}
		if !providerConfigured(provider, providers) {
			return nil, fmt.Errorf("model alias %q targets unconfigured provider %q", name, provider)
		}
		aliases[name] = resolvedModelRoute{provider: provider, effectiveProvider: provider, model: model}
	}
	return aliases, nil
}
