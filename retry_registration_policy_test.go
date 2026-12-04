package wormhole

import (
	"fmt"
	"testing"
	"time"

	"github.com/garyblankenship/wormhole/v4/types"
	"github.com/garyblankenship/wormhole/v4/wormholetest"
)

func TestApprovedRetryRegistrationPrecedence(t *testing.T) {
	t.Parallel()
	for _, route := range []string{"openai", "codex", "local"} {
		for _, routeBudget := range []int{-1, 0, 4} {
			for _, globalBudget := range []int{-1, 0, 2} {
				for _, globalFirst := range []bool{false, true} {
					name := fmt.Sprintf("%s/route_%d/global_%d/first_%t", route, routeBudget, globalBudget, globalFirst)
					t.Run(name, func(t *testing.T) {
						t.Parallel()
						cfg := types.ProviderConfig{}
						if routeBudget >= 0 {
							cfg.MaxRetries = &routeBudget
						}
						var registration Option
						switch route {
						case "openai":
							registration = WithOpenAI("test-key", cfg)
						case "codex":
							registration = WithCodex("unused-auth-file", cfg)
						case "local":
							registration = WithLocalOpenAI("https://local.example/v1", cfg)
						}
						opts := []Option{WithDiscovery(false), registration}
						if globalBudget >= 0 {
							global := WithRetries(globalBudget, time.Millisecond)
							if globalFirst {
								opts = append([]Option{global}, opts...)
							} else {
								opts = append(opts, global)
							}
						}
						client := New(opts...)
						t.Cleanup(func() { _ = client.Close() })
						var received types.ProviderConfig
						client.providerFactories[route] = func(c types.ProviderConfig) (types.Provider, error) {
							received = c
							return wormholetest.NewMockProvider(route), nil
						}
						config, err := client.configuredProviderConfig(route)
						if err != nil {
							t.Fatal(err)
						}
						provider, err := client.createProviderWithConfig(route, config)
						if err != nil {
							t.Fatal(err)
						}
						t.Cleanup(func() { _ = provider.Close() })
						want := routeBudget
						if want < 0 {
							if route == "codex" || route == "local" {
								want = 0
							} else {
								want = globalBudget
							}
						}
						if want < 0 {
							if received.MaxRetries != nil {
								t.Fatalf("retry count = %d, want environment/SDK default", *received.MaxRetries)
							}
						} else if received.MaxRetries == nil || *received.MaxRetries != want {
							t.Fatalf("retry count = %v, want %d", received.MaxRetries, want)
						}
					})
				}
			}
		}
	}
}
