package source

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"google.golang.org/protobuf/proto"

	"mycontext/internal/config"
	"mycontext/internal/output"
	"mycontext/internal/tokenize"
)

type RelatedSource struct {
	target    string
	topN      int
	minScore  float64
	noTarget  bool
	indexPath string
	exts      []string
	root      string
}

func NewRelatedSource(cfg *config.Config) *RelatedSource {
	idx := cfg.RelatedIndex
	if idx == "" {
		idx = cfg.IndexPath
	}
	top := cfg.RelatedTop
	if top <= 0 {
		top = 20
	}
	return &RelatedSource{
		target:    cfg.Related,
		topN:      top,
		minScore:  cfg.RelatedMin,
		noTarget:  cfg.RelatedNoTarget,
		indexPath: idx,
		exts:      cfg.Extensions,
		root:      cfg.SearchDir,
	}
}

func (s *RelatedSource) Header() string {
	return fmt.Sprintf("========== RELATED TO: %s ==========\n\n",
		filepath.ToSlash(s.target))
}

type relatedCandidate struct {
	path    string
	signals map[string]float64
	score   float64
}

func (s *RelatedSource) Collect() ([]string, error) {
	content, err := os.ReadFile(s.target)
	if err != nil {
		return nil, fmt.Errorf("read target %q: %w", s.target, err)
	}
	tgtTokens := filterRelatedStopwords(tokenize.Tokenize(string(content)))
	if len(tgtTokens) == 0 {
		return nil, fmt.Errorf("target %q: no tokens after stopword filter", s.target)
	}

	var cands []relatedCandidate
	if idx, ok := s.loadIndex(); ok && s.indexCoversExts(idx) {
		fmt.Fprintf(os.Stderr, "[related] mode A: index %s (%d files)\n",
			s.indexPath, len(idx.Files))
		cands = s.scoreFromIndex(tgtTokens, idx)
	} else {
		fmt.Fprintf(os.Stderr, "[related] mode B: scanning %s\n", s.root)
		cands = s.scoreFromScan(tgtTokens)
	}

	if len(cands) == 0 {
		return nil, fmt.Errorf("no related files found")
	}

	normalizeRelated(cands)
	for i := range cands {
		cands[i].score = 1.0*cands[i].signals["cosine"] +
			0.5*cands[i].signals["name"] +
			0.3*cands[i].signals["path"] +
			0.3*cands[i].signals["sameDir"]
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].score != cands[j].score {
			return cands[i].score > cands[j].score
		}
		return cands[i].path < cands[j].path
	})

	limit := s.topN
	if !s.noTarget {
		limit++
	}
	var result []string
	if !s.noTarget {
		result = append(result, filepath.Clean(s.target))
	}
	for _, c := range cands {
		if len(result) >= limit {
			break
		}
		if c.score < s.minScore {
			break
		}
		result = append(result, c.path)
	}
	return result, nil
}

func (s *RelatedSource) loadIndex() (*output.InvertedIndex, bool) {
	if s.indexPath == "" {
		return nil, false
	}
	data, err := os.ReadFile(s.indexPath)
	if err != nil {
		return nil, false
	}
	idx := &output.InvertedIndex{}
	if err := proto.Unmarshal(data, idx); err != nil {
		return nil, false
	}
	return idx, true
}

func (s *RelatedSource) indexCoversExts(idx *output.InvertedIndex) bool {
	if len(s.exts) == 0 {
		return true
	}
	covered := map[string]bool{}
	for _, f := range idx.Files {
		covered[strings.ToLower(filepath.Ext(f))] = true
	}
	for _, e := range s.exts {
		if !covered[strings.ToLower(e)] {
			return false
		}
	}
	return true
}

func (s *RelatedSource) scoreFromIndex(tgtTokens []string, idx *output.InvertedIndex) []relatedCandidate {
	N := len(idx.Files)
	if N == 0 {
		return nil
	}

	idf := func(df int) float64 {
		return math.Log(1 + float64(N)/(1+float64(df)))
	}

	tgtTF := map[string]int{}
	for _, t := range tgtTokens {
		tgtTF[t]++
	}
	tgtVec := map[string]float64{}
	var tgtNormSq float64
	for w, c := range tgtTF {
		df := 0
		if pl, ok := idx.Index[w]; ok {
			df = len(pl.Postings)
		}
		v := float64(c) * idf(df)
		tgtVec[w] = v
		tgtNormSq += v * v
	}
	tgtNorm := math.Sqrt(tgtNormSq)
	if tgtNorm == 0 {
		return nil
	}

	dot := map[uint32]float64{}
	for w, tv := range tgtVec {
		pl, ok := idx.Index[w]
		if !ok {
			continue
		}
		wIdf := idf(len(pl.Postings))
		for _, p := range pl.Postings {
			dot[p.FileId] += tv * float64(p.Count) * wIdf
		}
	}

	normSq := make(map[uint32]float64, N)
	for w, pl := range idx.Index {
		if _, skip := relatedStopwords[w]; skip {
			continue
		}
		wIdf := idf(len(pl.Postings))
		for _, p := range pl.Postings {
			v := float64(p.Count) * wIdf
			normSq[p.FileId] += v * v
		}
	}

	tgtClean := normalizeRelatedPath(s.target)
	var cands []relatedCandidate
	for id, raw := range idx.Files {
		path := normalizeRelatedPath(raw)
		if path == tgtClean {
			continue
		}
		if !MatchExtension(filepath.Base(path), s.exts) {
			continue
		}
		var cos float64
		if ns := normSq[uint32(id)]; ns > 0 {
			cos = dot[uint32(id)] / (math.Sqrt(ns) * tgtNorm)
		}
		cands = append(cands, relatedCandidate{
			path: path,
			signals: map[string]float64{
				"cosine":  cos,
				"name":    relatedNameSim(s.target, path),
				"path":    relatedPathProx(s.target, path),
				"sameDir": relatedSameDir(s.target, path),
			},
		})
	}
	return cands
}

func (s *RelatedSource) scoreFromScan(tgtTokens []string) []relatedCandidate {
	type fileData struct {
		path string
		tf   map[string]int
	}
	var files []fileData
	df := map[string]int{}
	tgtClean := normalizeRelatedPath(s.target)

	_ = filepath.WalkDir(s.root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if shouldSkipRelatedDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !MatchExtension(d.Name(), s.exts) {
			return nil
		}
		if normalizeRelatedPath(p) == tgtClean {
			return nil
		}
		content, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		toks := filterRelatedStopwords(tokenize.Tokenize(string(content)))
		if len(toks) == 0 {
			return nil
		}
		tf := map[string]int{}
		seen := map[string]struct{}{}
		for _, t := range toks {
			tf[t]++
			if _, ok := seen[t]; !ok {
				seen[t] = struct{}{}
				df[t]++
			}
		}
		files = append(files, fileData{path: normalizeRelatedPath(p), tf: tf})
		return nil
	})

	N := len(files)
	if N == 0 {
		return nil
	}

	idf := func(dfw int) float64 {
		return math.Log(1 + float64(N)/(1+float64(dfw)))
	}

	tgtTF := map[string]int{}
	for _, t := range tgtTokens {
		tgtTF[t]++
	}
	tgtVec := map[string]float64{}
	var tgtNormSq float64
	for w, c := range tgtTF {
		v := float64(c) * idf(df[w])
		tgtVec[w] = v
		tgtNormSq += v * v
	}
	tgtNorm := math.Sqrt(tgtNormSq)
	if tgtNorm == 0 {
		return nil
	}

	var cands []relatedCandidate
	for _, f := range files {
		var dot, normSq float64
		for w, c := range f.tf {
			v := float64(c) * idf(df[w])
			normSq += v * v
			if tv, ok := tgtVec[w]; ok {
				dot += tv * v
			}
		}
		var cos float64
		if normSq > 0 {
			cos = dot / (math.Sqrt(normSq) * tgtNorm)
		}
		cands = append(cands, relatedCandidate{
			path: f.path,
			signals: map[string]float64{
				"cosine":  cos,
				"name":    relatedNameSim(s.target, f.path),
				"path":    relatedPathProx(s.target, f.path),
				"sameDir": relatedSameDir(s.target, f.path),
			},
		})
	}
	return cands
}

func normalizeRelated(cands []relatedCandidate) {
	for _, k := range []string{"cosine", "name", "path", "sameDir"} {
		var max float64
		for _, c := range cands {
			if v := c.signals[k]; v > max {
				max = v
			}
		}
		if max <= 0 {
			continue
		}
		for i := range cands {
			cands[i].signals[k] /= max
		}
	}
}

func normalizeRelatedPath(p string) string {
	return filepath.ToSlash(filepath.Clean(p))
}

func relatedSameDir(a, b string) float64 {
	if filepath.Dir(normalizeRelatedPath(a)) == filepath.Dir(normalizeRelatedPath(b)) {
		return 1.0
	}
	return 0.0
}

func relatedPathProx(a, b string) float64 {
	sa := strings.Split(filepath.Dir(normalizeRelatedPath(a)), "/")
	sb := strings.Split(filepath.Dir(normalizeRelatedPath(b)), "/")
	common := 0
	for i := 0; i < len(sa) && i < len(sb); i++ {
		if sa[i] != sb[i] {
			break
		}
		common++
	}
	dist := (len(sa) - common) + (len(sb) - common)
	return 1.0 / (1.0 + float64(dist))
}

func relatedBaseStem(p string) string {
	base := filepath.Base(p)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func relatedNameSim(a, b string) float64 {
	sa := relatedNameTokens(relatedBaseStem(a))
	sb := relatedNameTokens(relatedBaseStem(b))
	sim := relatedJaccard(sa, sb)

	la := strings.ToLower(relatedBaseStem(a))
	lb := strings.ToLower(relatedBaseStem(b))
	if la == lb {
		sim += 1.0
	} else if strings.HasPrefix(la, lb) || strings.HasPrefix(lb, la) {
		sim += 0.4
	}
	return sim
}

func relatedNameTokens(stem string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, w := range tokenize.SplitCamelCase(stem) {
		for _, part := range strings.FieldsFunc(w, func(r rune) bool {
			return r == '-' || r == '_' || r == '.'
		}) {
			part = strings.ToLower(strings.TrimSpace(part))
			if part != "" {
				out[part] = struct{}{}
			}
		}
	}
	return out
}

func relatedJaccard(a, b map[string]struct{}) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 0
	}
	inter := 0
	for k := range a {
		if _, ok := b[k]; ok {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

var relatedStopwords = map[string]struct{}{
	"const": {}, "function": {}, "import": {}, "export": {}, "from": {},
	"this": {}, "return": {}, "await": {}, "async": {}, "var": {}, "let": {},
	"true": {}, "false": {}, "null": {}, "undefined": {}, "typeof": {},
	"class": {}, "extends": {}, "new": {}, "if": {}, "else": {}, "for": {},
	"while": {}, "switch": {}, "case": {}, "break": {}, "continue": {},
	"try": {}, "catch": {}, "throw": {}, "finally": {}, "use": {}, "strict": {},
	"public": {}, "private": {}, "protected": {}, "static": {}, "final": {},
	"void": {}, "int": {}, "long": {}, "short": {}, "byte": {}, "char": {},
	"boolean": {}, "double": {}, "float": {}, "interface": {}, "implements": {},
	"package": {}, "abstract": {}, "synchronized": {}, "native": {}, "throws": {},
	"instanceof": {}, "super": {}, "string": {},
	"func": {}, "type": {}, "struct": {}, "map": {}, "chan": {}, "go": {},
	"defer": {}, "select": {}, "range": {}, "nil": {},
	"div": {}, "span": {}, "width": {}, "height": {}, "color": {},
	"background": {}, "display": {}, "margin": {}, "padding": {}, "font": {},
	"href": {}, "src": {}, "id": {}, "style": {}, "block": {}, "none": {},
	"auto": {}, "px": {}, "em": {}, "rem": {}, "rgb": {}, "rgba": {},
	"get": {}, "set": {}, "the": {}, "and": {}, "not": {}, "but": {},
	"with": {}, "has": {}, "have": {},
}

func filterRelatedStopwords(toks []string) []string {
	out := make([]string, 0, len(toks))
	for _, t := range toks {
		if _, skip := relatedStopwords[t]; skip {
			continue
		}
		out = append(out, t)
	}
	return out
}

var relatedSkipDirs = map[string]struct{}{
	".git": {}, "node_modules": {}, ".idea": {}, "dist": {}, "build": {},
	"coverage": {}, ".next": {}, ".nuxt": {}, "target": {}, "out": {},
	"vendor": {}, "__pycache__": {}, ".venv": {}, "venv": {},
}

func shouldSkipRelatedDir(name string) bool {
	_, ok := relatedSkipDirs[name]
	return ok
}
