// Package providers is the registration point: adding a provider module
// means adding it to All() and touching nothing else (spec: Provider seam).
package providers

import (
	"github.com/roks0n/tokenpoor/internal/engine"
	"github.com/roks0n/tokenpoor/internal/provider/anthropic"
	"github.com/roks0n/tokenpoor/internal/provider/openai"
)

func All() []engine.Provider {
	return []engine.Provider{
		anthropic.Provider{},
		openai.Provider{},
	}
}
