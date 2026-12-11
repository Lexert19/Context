package source

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"mycontext/internal/config"
)

type RelatedSource struct {
	target     string
	topN       int
	minScore   float64
	noTarget   bool
	exts       []string
	graphPath  string
	graphD     float64
	graphIters int
}

func NewRelatedSource(cfg *config.Config) *RelatedSource {
	top := cfg.GraphTop
	if top <= 0 {
		top = 20
	}
	d := cfg.GraphD
	if d <= 0 || d >= 1 {
		d = 0.7
	}
	iters := cfg.GraphIters
	if iters <= 0 {
		iters = 30
	}
	return &RelatedSource{
		target:     cfg.FromGraph,
		topN:       top,
		minScore:   cfg.GraphMin,
		noTarget:   cfg.GraphNoTarget,
		exts:       cfg.Extensions,
		graphPath:  cfg.GraphPath,
		graphD:     d,
		graphIters: iters,
	}
}

func (s *RelatedSource) Header() string {
	return fmt.Sprintf("========== RELATED TO: %s ==========\n\n",
		normalizeGraphPath(s.target))
}

func (s *RelatedSource) Collect() ([]string, error) {
	g, err := LoadGraph(s.graphPath)
	if err != nil {
		return nil, fmt.Errorf(
			"graph not found at %q — build it first with: context --graph <exts...>: %w",
			s.graphPath, err)
	}

	tid, resolvedTarget, err := resolveGraphTarget(g, s.target, s.graphPath)
	if err != nil {
		return nil, err
	}

	scores := g.PersonalizedPageRank(tid, s.graphD, s.graphIters)

	type hit struct {
		path  string
		score float64
	}
	hits := make([]hit, 0, len(g.Files))
	for id, fpath := range g.Files {
		if id == tid || scores[id] <= 0 {
			continue
		}
		if !MatchExtension(path.Base(fpath), s.exts) {
			continue
		}
		w := roleWeight(ClassifyRole(fpath))
		hits = append(hits, hit{path: fpath, score: scores[id] * w})
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].path < hits[j].path
	})

	var selected []hit
	for _, h := range hits {
		if len(selected) >= s.topN {
			break
		}
		if h.score < s.minScore {
			break
		}
		selected = append(selected, h)
	}

	fmt.Fprintf(os.Stderr, "[graph] %s (%d nodes) -> %d related for %s\n",
		s.graphPath, len(g.Files), len(selected), resolvedTarget)
	for _, h := range selected {
		fmt.Fprintf(os.Stderr, "  %.4f  %s\n", h.score, h.path)
	}

	result := make([]string, 0, len(selected)+1)
	if !s.noTarget {
		result = append(result, filepath.FromSlash(resolvedTarget))
	}
	for _, h := range selected {
		result = append(result, filepath.FromSlash(h.path))
	}
	return result, nil
}

func resolveGraphTarget(g *Graph, raw, graphPath string) (int, string, error) {
	clean := normalizeGraphPath(raw)
	if id, ok := g.FileId[clean]; ok {
		return id, g.Files[id], nil
	}

	var matches []int
	for id, f := range g.Files {
		if f == clean || strings.HasSuffix(f, "/"+clean) {
			matches = append(matches, id)
		}
	}

	if len(matches) == 1 {
		id := matches[0]
		fmt.Fprintf(os.Stderr, "[graph] resolved %q -> %s\n", raw, g.Files[id])
		return id, g.Files[id], nil
	}

	if len(matches) > 1 {
		limit := len(matches)
		if limit > 5 {
			limit = 5
		}
		var names []string
		for _, id := range matches[:limit] {
			names = append(names, g.Files[id])
		}
		return -1, "", fmt.Errorf(
			"target %q is ambiguous (%d matches in %s: %s)",
			raw, len(matches), graphPath, strings.Join(names, ", "))
	}

	return -1, "", fmt.Errorf(
		"target %q not in graph %q — rebuild with: context --graph <exts...>",
		raw, graphPath)
}
