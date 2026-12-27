package llamaflags

import (
	"context"
	"errors"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tryemys/emys/v2/pkg/embedding"
)

func TestRegisterRejectsInvalidFlags(t *testing.T) {
	for _, arg := range []string{"-model=", "-model=  ", "-llama-revision=v1", "-dimensions=2", "-context-tokens=512"} {
		t.Run(arg, func(t *testing.T) {
			fs := flag.NewFlagSet("test", flag.ContinueOnError)
			fs.SetOutput(io.Discard)
			Register(fs)
			if err := fs.Parse([]string{arg}); err == nil {
				t.Fatalf("accepted %q", arg)
			}
		})
	}
}

func TestRegisterDiscovery(t *testing.T) {
	const meta = `{"vocab_type":2,"n_vocab":1000,"n_ctx_train":512,"n_ctx":512,"n_embd":2,"n_params":1000,"size":2000,"ftype":"F16"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"data":[{"id":"org/Model:v1","meta":`+meta+`},{"id":"org/Model:v2","meta":`+meta+`}]}`)
	}))
	defer server.Close()
	discover := func(ctx context.Context, args ...string) (embedding.Client, error) {
		t.Helper()
		fs := flag.NewFlagSet("test", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		newClient := Register(fs)
		if err := fs.Parse(append([]string{"-llama-url=" + server.URL}, args...)); err != nil {
			t.Fatal(err)
		}
		return newClient(ctx)
	}
	first, err := discover(t.Context(), "-model=org/Model:v1")
	if err != nil {
		t.Fatal(err)
	}
	second, err := discover(t.Context(), "-model=org/Model:v2")
	if err != nil {
		t.Fatal(err)
	}
	a, b := first.Model(), second.Model()
	if a.ID != "org/Model:v1" || b.ID != "org/Model:v2" || a.Revision == b.Revision {
		t.Fatalf("expected independent model identities: %+v, %+v", a, b)
	}
	if _, err := discover(t.Context()); err == nil || !strings.Contains(err.Error(), "multiple models") {
		t.Fatalf("ambiguous selection: %v", err)
	}
	if _, err := discover(t.Context(), "-model=org/Model"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("partial model ID: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), -time.Second)
	defer cancel()
	if _, err := discover(ctx, "-model=org/Model:v1"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired discovery context: %v", err)
	}
}

func TestRegisterIncompleteMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"data":[{"id":"broken","meta":{"n_ctx":512,"n_embd":2}}]}`)
	}))
	defer server.Close()
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	newClient := Register(fs)
	if err := fs.Parse([]string{"-llama-url=" + server.URL}); err != nil {
		t.Fatal(err)
	}
	_, err := newClient(t.Context())
	for _, field := range []string{"broken", "size", "ftype", "/v1/models", "llama-server version"} {
		if err == nil || !strings.Contains(err.Error(), field) {
			t.Fatalf("expected %q in discovery error, got %v", field, err)
		}
	}
}
