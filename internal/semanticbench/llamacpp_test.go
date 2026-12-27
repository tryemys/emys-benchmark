package semanticbench

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/tryemys/emys-benchmarks/internal/llamaflags"
	"github.com/tryemys/emys/v2/pkg/embedding"
	"github.com/tryemys/emys/v2/pkg/semantic/service"
)

func TestLlamaPrefixes(t *testing.T) {
	wiki, queries := wikiInputs(t)
	for _, tc := range []struct {
		name  string
		args  []string
		doc   string
		query string
	}{
		{"automatic selection", nil, "Tree\nOak", "plantlife"},
		{"exact ID without defaults", []string{"-model=nomic-embed-text"}, "Tree\nOak", "plantlife"},
		{"both prefixes", []string{"-model=nomic-embed-text", "-document-prefix=search_document: ", "-query-prefix=search_query: "},
			"search_document: Tree\nOak", "search_query: plantlife"},
		{"document only", []string{"-document-prefix=doc: ", "-query-prefix="}, "doc: Tree\nOak", "plantlife"},
		{"query only", []string{"-document-prefix=", "-query-prefix=q: "}, "Tree\nOak", "q: plantlife"},
		{"clear both", []string{"-document-prefix=d:", "-query-prefix=q:", "-document-prefix=", "-query-prefix="},
			"Tree\nOak", "plantlife"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var inputs []string
			mux := http.NewServeMux()
			mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, `{"data":[{"id":"nomic-embed-text","meta":{"vocab_type":2,"n_vocab":1000,
					"n_ctx_train":512,"n_ctx":512,"n_embd":2,"n_params":1000,"size":2000,"ftype":"F16"}}]}`)
			})
			mux.HandleFunc("POST /v1/embeddings", func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Model string
					Input []string
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model != "nomic-embed-text" || len(req.Input) != 1 {
					t.Errorf("unexpected request: %+v, error: %v", req, err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				mu.Lock()
				inputs = append(inputs, req.Input...)
				mu.Unlock()
				fmt.Fprint(w, `{"model":"nomic-embed-text","data":[{"index":0,"embedding":[1,0]}]}`)
			})
			server := httptest.NewServer(mux)
			defer server.Close()
			fs := flag.NewFlagSet("test", flag.ContinueOnError)
			newClient := llamaflags.Register(fs)
			if err := fs.Parse(append([]string{"-llama-url=" + server.URL}, tc.args...)); err != nil {
				t.Fatal(err)
			}
			client, err := newClient(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := service.DefaultConfig(client.Model())
			if err != nil {
				t.Fatal(err)
			}
			opts := LiveOptions{Config: cfg, Workers: 1, Batch: 1}
			report, err := RunWiki(t.Context(), wiki, 1, []string{"plantlife"}, client, opts)
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(t.TempDir(), "dataset")
			if _, err := GenerateDataset(t.Context(), newClient, wiki, queries, dir, 1, 1); err != nil {
				t.Fatal(err)
			}
			checkExportModel(t, dir, report, client.Model())
			// Live indexes before searching; dataset generation encodes queries first.
			mu.Lock()
			defer mu.Unlock()
			if want := []string{tc.doc, tc.query, tc.query, tc.doc}; !slices.Equal(inputs, want) {
				t.Errorf("embedding inputs = %q, want %q", inputs, want)
			}
		})
	}
}

func checkExportModel(t *testing.T, dir string, report LiveReport, want embedding.Model) {
	t.Helper()
	d, err := loadDataset(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	got := embedding.Model{
		ID: d.Model, Revision: d.Revision, Dimensions: d.Dimensions, ContextTokens: d.ContextTokens,
		DocumentPrefix: d.DocumentPrefix, QueryPrefix: d.QueryPrefix,
	}
	if report.Model == nil || *report.Model != want || got != want {
		t.Fatalf("live=%+v dataset=%+v want=%+v", report.Model, got, want)
	}
}

func TestLlamaModelIdentity(t *testing.T) {
	const models = `{"data":[{"id":"bge-m3","meta":{"vocab_type":2,"n_vocab":250002,"n_ctx_train":8192,"n_ctx":4096,"n_embd":1024,"n_params":567000000,"size":1134000000,"ftype":"F16"}}]}`
	want := embedding.Model{
		ID: "bge-m3", Dimensions: 1024, ContextTokens: 4096,
		Revision: "meta:v1:8f7242b49a039a69c9be46c5a0ccb8506f06767e6e1e0e885c9e9154b3e9a298",
	}
	var discoveries, probes atomic.Int32
	var loaded, changeOnEmbed, changed atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/models":
			discoveries.Add(1)
			switch {
			case !loaded.Load():
				io.WriteString(w, `{"data":[{"id":"bge-m3","status":{"value":"unloaded"}}]}`)
			case changed.Load():
				io.WriteString(w, strings.Replace(models, "1134000000", "1134000001", 1))
			default:
				io.WriteString(w, models)
			}
		case "POST /v1/embeddings":
			if !loaded.Swap(true) {
				probes.Add(1)
			}
			if changeOnEmbed.Load() {
				changed.Store(true)
			}
			io.WriteString(w, `{"model":"bge-m3","data":[{"index":0,"embedding":[1`+strings.Repeat(",0", 1023)+`]}]}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	fs := flag.NewFlagSet("live", flag.ContinueOnError)
	newClient := llamaflags.Register(fs)
	if err := fs.Parse([]string{"-llama-url=" + server.URL, "-model=bge-m3"}); err != nil {
		t.Fatal(err)
	}
	client, err := newClient(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if client.Model() != want || probes.Load() != 1 || discoveries.Load() != 2 {
		t.Fatalf("cold discovery: model=%+v probes=%d lookups=%d", client.Model(), probes.Load(), discoveries.Load())
	}
	wiki, queries := wikiInputs(t)
	cfg, err := service.DefaultConfig(client.Model())
	if err != nil {
		t.Fatal(err)
	}
	opts := LiveOptions{Config: cfg, Workers: 2, Batch: 1, EmbedBatch: 8}
	report, err := RunWiki(t.Context(), wiki, 1, []string{"plantlife"}, client, opts)
	if err != nil {
		t.Fatal(err)
	}
	if report.DocumentEmbed.Calls != 1 || report.QueryEmbed.Calls != 1 || discoveries.Load() != 2 {
		t.Fatalf("unexpected measured calls: %+v", report)
	}
	if p := report.Parameters; p == nil || p.Workers != 2 || p.EmbedBatch != 8 || p.Batch != 1 {
		t.Fatalf("run parameters: %+v", p)
	}
	dir := filepath.Join(t.TempDir(), "dataset")
	if _, err := GenerateDataset(t.Context(), newClient, wiki, queries, dir, 1, 1); err != nil {
		t.Fatal(err)
	}
	checkExportModel(t, dir, report, want)

	changeOnEmbed.Store(true)
	parent := t.TempDir()
	_, err = GenerateDataset(t.Context(), newClient, wiki, queries, filepath.Join(parent, "changed"), 1, 1)
	if err == nil || !strings.Contains(err.Error(), "model changed") {
		t.Fatalf("expected changed model error, got %v", err)
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
		t.Fatalf("partial export: %v, %v", entries, err)
	}
	current, err := newClient(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if current.Model().Revision == want.Revision || client.Model() != want {
		t.Fatalf("size change: original=%+v current=%+v", client.Model(), current.Model())
	}
}
