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

	Related         string
	RelatedTop      int
	RelatedMin      float64
	RelatedNoTarget bool
	RelatedIndex    string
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

	fs.StringVar(&cfg.Related, "related", "", "")
	fs.IntVar(&cfg.RelatedTop, "related-top", 20, "")
	fs.Float64Var(&cfg.RelatedMin, "related-min", 0.05, "")
	fs.BoolVar(&cfg.RelatedNoTarget, "related-no-target", false, "")
	fs.StringVar(&cfg.RelatedIndex, "related-index", "", "")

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
  <extensions...>          Scan directory for specific extensions (e.g. .go .ts)
  -r, --review             Git review mode: dump changed files + git diff against main/master
  -c, --changed            Git changed mode: dump content of changed files only (no diff)
  -F, --from-file [path]   Read file list from file (default: .idea/selectedFiles.txt)
  --related <path>         Find files most related to <path> by tokens, name, path

OPTIONS:
  -d, --dir <path>         Search directory (default: ".")
  -o, --output <path>      Output file path (default: .idea/output.txt or output.txt)
  -l, --list-only          List matching file paths only, omit contents
  -p, --path-header        Include path header before file content
  --append-review [file]   Append review notes from .idea/review (or specified file)
  --index-words            Build unique words index into .idea/word_index.json
  -h, --help               Show this help message
  --from-index "w1, w2, ..."  Output files that contain any of these indexed words
                              (uses .idea/word_index.json, sorted by relevance)
  --index-path <path>         Override index location (default .idea/word_index.json)
  --related-top <n>        Number of related files to output (default 20)
  --related-min <float>    Minimum score to keep a file (default 0.05, 0 = no cutoff)
  --related-no-target      Do not prepend the target file itself to the output
  --related-index <path>   Word index used for --related
                             (default .idea/word_index.pb; falls back to scan
                              if missing or missing requested extensions)

EXAMPLES:
  context .go .sql
  context -r
  context -F
  context --index-words .go
  context --from-index "authentication, auth"
  context --related src/views/dashboard/dashboardView.js .java .js .ftl .css .go .html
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
