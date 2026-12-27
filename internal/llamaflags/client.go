// Package llamaflags shares llama-server flags between online commands.
package llamaflags

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/tryemys/emys/v2/integrations/llamacpp"
	"github.com/tryemys/emys/v2/pkg/embedding"
)

// Register returns a factory that discovers the model after flag parsing.
func Register(fs *flag.FlagSet) func(context.Context) (embedding.Client, error) {
	baseURL := fs.String("llama-url", "http://127.0.0.1:8080", "llama-server base URL (direct or router)")
	var cfg llamacpp.ModelConfig
	fs.Func("model", "exact `ID` from emys-models (optional for a single model)", func(id string) error {
		if strings.TrimSpace(id) == "" {
			return errors.New("expected a non-empty model ID")
		}
		cfg.Model = id
		return nil
	})
	fs.StringVar(&cfg.DocumentPrefix, "document-prefix", "", "document prefix, including any trailing space")
	fs.StringVar(&cfg.QueryPrefix, "query-prefix", "", "query prefix, including any trailing space")
	return func(ctx context.Context) (embedding.Client, error) {
		api, err := llamacpp.New(*baseURL)
		if err != nil {
			return nil, err
		}
		fmt.Fprintln(fs.Output(), "Discovering llama-server model; a probe may load weights into memory.")
		return api.Embedding(ctx, cfg)
	}
}
