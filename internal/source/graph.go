package source

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strings"
)

type GraphEdge struct {
	To int     `json:"to"`
	W  float64 `json:"w"`
}

type Graph struct {
	Files    []string      `json:"files"`
	OutEdges [][]GraphEdge `json:"out_edges"`

	// runtime, nie serializowane
	FileId map[string]int `json:"-"`
	OutSum []float64      `json:"-"`
}

func normalizeGraphPath(p string) string {
	return path.Clean(strings.ReplaceAll(p, "\\", "/"))
}

// AddEdge dodaje krawędź (sumuje wagi, jeśli już istnieje).
func (g *Graph) AddEdge(from, to int, w float64) {
	if from < 0 || from >= len(g.Files) || to < 0 || to >= len(g.Files) || from == to || w <= 0 {
		return
	}
	for i, e := range g.OutEdges[from] {
		if e.To == to {
			g.OutEdges[from][i].W += w
			return
		}
	}
	g.OutEdges[from] = append(g.OutEdges[from], GraphEdge{To: to, W: w})
}

func (g *Graph) finalize() {
	g.FileId = make(map[string]int, len(g.Files))
	for i, f := range g.Files {
		g.FileId[f] = i
		g.FileId[normalizeGraphPath(f)] = i
	}
	g.OutSum = make([]float64, len(g.Files))
	for i, edges := range g.OutEdges {
		for _, e := range edges {
			g.OutSum[i] += e.W
		}
	}
}

func (g *Graph) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := json.Marshal(g)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

func LoadGraph(path string) (*Graph, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	g := &Graph{}
	if err := json.Unmarshal(data, g); err != nil {
		return nil, err
	}
	g.finalize()
	return g, nil
}

// PersonalizedPageRank — random walk z restartem do węzła target.
// d = damping (0.7 zalecane: bliżej targetu, mniej szumu z dalekich kuzynów).
func (g *Graph) PersonalizedPageRank(target int, d float64, iters int) []float64 {
	n := len(g.Files)
	if target < 0 || target >= n {
		return nil
	}
	score := make([]float64, n)
	next := make([]float64, n)
	score[target] = 1.0

	for it := 0; it < iters; it++ {
		for i := range next {
			next[i] = 0
		}
		dangling := 0.0
		for u := 0; u < n; u++ {
			if score[u] == 0 {
				continue
			}
			if g.OutSum[u] == 0 {
				dangling += score[u]
				continue
			}
			contrib := d * score[u] / g.OutSum[u]
			for _, e := range g.OutEdges[u] {
				next[e.To] += contrib * e.W
			}
		}
		next[target] += (1 - d) + d*dangling
		score, next = next, score
	}
	return score
}
