package config

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	SearchDir    string
	OutputFile   string
	FromPath     string
	FromIndex    []string
	IndexPath    string
	ReviewMode   bool
	ChangedMode  bool
	ListOnly     bool
	PathHeader   bool
	IndexWords   bool
	ReviewArg    string
	AppendReview bool
	Extensions   []string

	BuildGraph    bool
	FromGraph     string
	GraphPath     string
	GraphTop      int
	GraphMin      float64
	GraphNoTarget bool
	GraphD        float64
	GraphIters    int
}

func Parse() (*Config, error) {
	cfg := &Config{}
	fs := flag.NewFlagSet("context", flag.ExitOnError)

	fs.Usage = printHelp(fs)

	bindString(fs, &cfg.SearchDir, ".", "d", "dir")
	bindString(fs, &cfg.OutputFile, "", "o", "output")
	bindString(fs, &cfg.FromPath, "", "F", "from-file", "selected")
	bindBool(fs, &cfg.ListOnly, false, "l", "list-only")
	bindBool(fs, &cfg.PathHeader, false, "p", "path-header")
	bindBool(fs, &cfg.ReviewMode, false, "r", "review")
	bindBool(fs, &cfg.ChangedMode, false, "c", "changed")
	bindBool(fs, &cfg.IndexWords, false, "index-words")

	bindBool(fs, &cfg.BuildGraph, false, "graph", "index-graph")
	bindString(fs, &cfg.FromGraph, "", "from-graph", "related")
	bindString(fs, &cfg.GraphPath, filepath.Join(".idea", "file_graph.json"), "graph-path", "related-graph-path")
	bindInt(fs, &cfg.GraphTop, 20, "graph-top", "related-top")
	bindFloat64(fs, &cfg.GraphMin, 0.0002, "graph-min", "related-min")
	bindBool(fs, &cfg.GraphNoTarget, false, "graph-no-target", "related-no-target")
	bindFloat64(fs, &cfg.GraphD, 0.7, "graph-d", "related-graph-d")
	bindInt(fs, &cfg.GraphIters, 30, "graph-iters", "related-graph-iters")

	var relatedGraphCompat bool
	fs.BoolVar(&relatedGraphCompat, "related-graph", true, "")

	cfg.IndexPath = filepath.Join(".idea", "word_index.pb")

	fs.Func("from-index", "comma-separated words; outputs files indexed with these words", func(s string) error {
		for _, w := range strings.Split(s, ",") {
			w = strings.TrimSpace(w)
			if w != "" {
				cfg.FromIndex = append(cfg.FromIndex, strings.ToLower(w))
			}
		}
		return nil
	})
	fs.StringVar(&cfg.IndexPath, "index-path", cfg.IndexPath, "")

	fs.Func("append-review", "", func(s string) error {
		cfg.AppendReview = true
		cfg.ReviewArg = s
		return nil
	})

	_ = fs.Parse(os.Args[1:])

	if cfg.FromPath == "true" || (containsArg("-F", "--from-file", "--selected") && cfg.FromPath == "") {
		cfg.FromPath = ".idea/selectedFiles.txt"
	}

	for _, ext := range fs.Args() {
		for _, part := range strings.Fields(ext) {
			part = strings.TrimSpace(part)
			if part != "" {
				if !strings.HasPrefix(part, ".") {
					part = "." + part
				}
				cfg.Extensions = append(cfg.Extensions, part)
			}
		}
	}

	if cfg.OutputFile == "" {
		cfg.OutputFile = defaultOutputPath()
	}

	return cfg, nil
}

func printHelp(fs *flag.FlagSet) func() {
	return func() {
		fmt.Fprintf(os.Stderr, `context - Context aggregator for LLM prompts

USAGE:
  context [options] [extensions...]

MODES (select one):
  <extensions...>             Scan directory for specific extensions (e.g. .go .ts)
  -r, --review                Git review mode: dump changed files + git diff against main/master
  -c, --changed               Git changed mode: dump content of changed files only (no diff)
  -F, --from-file [path]      Read file list from file (default: .idea/selectedFiles.txt)
  --graph <exts...>           Build file relation graph into .idea/file_graph.json
  --from-graph <path>         Output network of files most related to <path> from the saved graph

OPTIONS:
  -d, --dir <path>            Search directory (default: ".")
  -o, --output <path>         Output file path (default: .idea/output.txt or output.txt)
  -l, --list-only             List matching file paths only, omit contents
  -p, --path-header           Include path header before file content
  --append-review [file]      Append review notes from .idea/review (or specified file)
  --index-words               Build unique words index into .idea/word_index.pb
  --from-index "w1, w2, ..."  Output files that contain any of these indexed words
  --index-path <path>         Override word index location (default: .idea/word_index.pb)
  --graph-path <path>         Graph location (default: .idea/file_graph.json)
  --graph-top <n>             Number of related files to output (default: 20)
  --graph-min <float>         Minimum PageRank score cutoff (default: 0.0002, 0 = no cutoff)
  --graph-no-target           Do not prepend the target file itself to the output
  --graph-d <float>           PageRank damping factor (default: 0.7)
  --graph-iters <n>           PageRank iterations (default: 30)
  -h, --help                  Show this help message

EXAMPLES:
  context .go .sql
  context -r
  context -F
  context --index-words .go
  context --from-index "authentication, auth"
  context --graph .java .ftl .js .css
  context --from-graph src/views/dashboard/dashboardView.js
  context --from-graph dashboardView.js -l
`)
	}
}

func defaultOutputPath() string {
	if info, err := os.Stat(".idea"); err == nil && info.IsDir() {
		return filepath.Join(".idea", "output.txt")
	}
	return "output.txt"
}

func bindString(fs *flag.FlagSet, target *string, def string, names ...string) {
	for _, name := range names {
		fs.StringVar(target, name, def, "")
	}
}

func bindBool(fs *flag.FlagSet, target *bool, def bool, names ...string) {
	for _, name := range names {
		fs.BoolVar(target, name, def, "")
	}
}

func bindInt(fs *flag.FlagSet, target *int, def int, names ...string) {
	for _, name := range names {
		fs.IntVar(target, name, def, "")
	}
}

func bindFloat64(fs *flag.FlagSet, target *float64, def float64, names ...string) {
	for _, name := range names {
		fs.Float64Var(target, name, def, "")
	}
}

func containsArg(names ...string) bool {
	for _, arg := range os.Args[1:] {
		for _, name := range names {
			if arg == name || strings.HasPrefix(arg, name+"=") {
				return true
			}
		}
	}
	return false
}
