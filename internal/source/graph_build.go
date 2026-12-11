package source

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// BuildGraph indeksuje wszystkie podane pliki i produkuje graf relacji.
func BuildGraph(files []string) (*Graph, error) {
	g := &Graph{
		Files:    make([]string, 0, len(files)),
		OutEdges: make([][]GraphEdge, 0, len(files)),
		FileId:   make(map[string]int, len(files)),
	}

	for _, f := range files {
		clean := normalizeGraphPath(f)
		if _, ok := g.FileId[clean]; ok {
			continue
		}
		g.FileId[clean] = len(g.Files)
		g.Files = append(g.Files, clean)
		g.OutEdges = append(g.OutEdges, nil)
	}
	g.OutSum = make([]float64, len(g.Files))

	byBase := map[string][]int{}
	byStem := map[string][]int{}
	viewBySuffix := map[string][]int{}
	urlDecls := map[string][]int{}

	javaPkg := make([]string, len(g.Files))
	javaByFQN := map[string][]int{}
	javaPkgFiles := map[string]map[string][]int{}
	goPkgFiles := map[string][]int{}

	// 1 pass — metadane plików, widoki FTL/HTML, deklaracje URL i pakiety Java/Go
	for id, f := range g.Files {
		base := path.Base(f)
		ext := strings.ToLower(path.Ext(base))
		stem := strings.TrimSuffix(base, path.Ext(base))

		byBase[base] = append(byBase[base], id)
		byStem[stem] = append(byStem[stem], id)

		if ext == ".ftl" || ext == ".html" || ext == ".htm" {
			noExt := strings.TrimSuffix(f, path.Ext(f))
			parts := strings.Split(noExt, "/")
			for i := range parts {
				suffix := strings.Join(parts[i:], "/")
				viewBySuffix[suffix] = append(viewBySuffix[suffix], id)
			}
		}

		if ext == ".go" {
			dir := path.Dir(f)
			goPkgFiles[dir] = append(goPkgFiles[dir], id)
			continue
		}

		if ext != ".java" {
			continue
		}

		content, err := os.ReadFile(filepath.FromSlash(f))
		if err != nil {
			continue
		}
		text := string(content)

		if m := reJavaPkg.FindStringSubmatch(text); len(m) == 2 {
			pkg := m[1]
			javaPkg[id] = pkg
			fqn := pkg + "." + stem
			javaByFQN[fqn] = append(javaByFQN[fqn], id)
			if javaPkgFiles[pkg] == nil {
				javaPkgFiles[pkg] = map[string][]int{}
			}
			javaPkgFiles[pkg][stem] = append(javaPkgFiles[pkg][stem], id)
		}

		for _, u := range extractJavaMappings(text) {
			urlDecls[u] = append(urlDecls[u], id)
		}
	}

	type edgeKey struct {
		kind string
		dst  int
	}

	// 2 pass — rozwiąż referencje i dodaj krawędzie
	for id, f := range g.Files {
		content, err := os.ReadFile(filepath.FromSlash(f))
		if err != nil {
			continue
		}
		text := string(content)
		ext := strings.ToLower(path.Ext(f))
		seen := map[edgeKey]bool{}

		addResolved := func(kind string, dsts []int) {
			w := refWeight(kind)
			srcRole := ClassifyRole(f)
			for _, dst := range dsts {
				if dst == id {
					continue
				}
				k := edgeKey{kind: kind, dst: dst}
				if seen[k] {
					continue
				}
				seen[k] = true

				g.AddEdge(id, dst, w)
				if isSymmetric(kind) {
					g.AddEdge(dst, id, w)
				} else {
					revMult := 0.5
					if srcRole == RoleTest {
						revMult = 0.2
					}
					g.AddEdge(dst, id, w*revMult)
				}
			}
		}

		// Go — ten sam pakiet i importy
		if ext == ".go" {
			dir := path.Dir(f)
			isTest := strings.HasSuffix(f, "_test.go")
			for _, peer := range goPkgFiles[dir] {
				if peer == id || strings.HasSuffix(g.Files[peer], "_test.go") {
					continue
				}
				if isTest {
					addResolved("autowired", []int{peer})
				} else {
					addResolved("import", []int{peer})
				}
			}
			for _, imp := range extractGoImports(text) {
				if !strings.Contains(imp, "/") {
					continue
				}
				for pkgDir, peers := range goPkgFiles {
					if pkgDir == "." {
						continue
					}
					if imp == pkgDir || strings.HasSuffix(imp, "/"+pkgDir) {
						var nonTest []int
						for _, p := range peers {
							if !strings.HasSuffix(g.Files[p], "_test.go") {
								nonTest = append(nonTest, p)
							}
						}
						addResolved("import", nonTest)
					}
				}
			}
			continue
		}

		// HTML / FTL / JS / TS / CSS
		for _, m := range reScriptSrc.FindAllStringSubmatch(text, -1) {
			addResolved("script", resolvePathRef(f, m[1], false, g, byBase, byStem))
		}
		for _, m := range reLinkHref.FindAllStringSubmatch(text, -1) {
			addResolved("link", resolvePathRef(f, m[1], false, g, byBase, byStem))
		}
		for _, m := range reInclude.FindAllStringSubmatch(text, -1) {
			addResolved("include", resolvePathRef(f, m[1], false, g, byBase, byStem))
		}

		if ext == ".js" || ext == ".ts" || ext == ".jsx" || ext == ".tsx" || ext == ".mjs" || ext == ".cjs" {
			for _, m := range reJsImport.FindAllStringSubmatch(text, -1) {
				addResolved("import", resolvePathRef(f, m[1], true, g, byBase, byStem))
			}
			for _, m := range reJsFetch.FindAllStringSubmatch(text, -1) {
				addResolved("url", resolveURL(m[1], urlDecls))
			}
		}

		if ext == ".ftl" || ext == ".html" || ext == ".htm" {
			for _, m := range reJsFetch.FindAllStringSubmatch(text, -1) {
				addResolved("url", resolveURL(m[1], urlDecls))
			}
		}

		if ext == ".css" || ext == ".scss" || ext == ".less" {
			for _, m := range reCssImport.FindAllStringSubmatch(text, -1) {
				addResolved("import", resolvePathRef(f, m[1], false, g, byBase, byStem))
			}
		}

		// Java
		if ext == ".java" {
			importedFQNs := map[string]string{}
			externalStems := map[string]bool{}
			var wildcardPkgs []string

			for _, m := range reJavaImport.FindAllStringSubmatch(text, -1) {
				pkgName, cls := m[1], m[2]
				if cls == "*" {
					wildcardPkgs = append(wildcardPkgs, pkgName)
					continue
				}
				fqn := pkgName + "." + cls
				if ids, ok := javaByFQN[fqn]; ok {
					importedFQNs[cls] = fqn
					addResolved("type-use", ids)
				} else {
					externalStems[cls] = true
				}
			}

			resolveJavaType := func(stem string) []int {
				if fqn, ok := importedFQNs[stem]; ok {
					return javaByFQN[fqn]
				}
				if externalStems[stem] || isCommonJavaLangType(stem) {
					return nil
				}
				if pkg := javaPkg[id]; pkg != "" {
					if ids := javaPkgFiles[pkg][stem]; len(ids) > 0 {
						return ids
					}
				}
				for _, wp := range wildcardPkgs {
					if ids := javaPkgFiles[wp][stem]; len(ids) > 0 {
						return ids
					}
				}
				return byStem[stem]
			}

			for _, m := range reAutowired.FindAllStringSubmatch(text, -1) {
				addResolved("autowired", resolveJavaType(m[1]))
			}
			for _, m := range reJavaExtends.FindAllStringSubmatch(text, -1) {
				for _, ident := range reUpperIdent.FindAllString(m[1], -1) {
					addResolved("type-use", resolveJavaType(ident))
				}
			}
			for _, m := range reJavaField.FindAllStringSubmatch(text, -1) {
				addResolved("type-use", resolveJavaType(m[1]))
			}
			for _, m := range reJavaNew.FindAllStringSubmatch(text, -1) {
				addResolved("type-use", resolveJavaType(m[1]))
			}
			for _, m := range reJavaGeneric.FindAllStringSubmatch(text, -1) {
				for _, ident := range reUpperIdent.FindAllString(m[1], -1) {
					addResolved("type-use", resolveJavaType(ident))
				}
			}

			isRestController := strings.Contains(text, "@RestController")
			for _, m := range reJavaViewReturn.FindAllStringSubmatch(text, -1) {
				val := strings.TrimSpace(m[1])
				if strings.HasPrefix(val, "redirect:") || strings.HasPrefix(val, "forward:") {
					targetURL := strings.TrimPrefix(strings.TrimPrefix(val, "redirect:"), "forward:")
					addResolved("url", resolveURL(targetURL, urlDecls))
					continue
				}
				if isRestController && strings.HasPrefix(m[0], "return") {
					continue
				}
				viewKey := strings.TrimPrefix(val, "/")
				viewKey = strings.TrimSuffix(viewKey, path.Ext(viewKey))
				if ids := viewBySuffix[viewKey]; len(ids) > 0 {
					addResolved("view", ids)
				}
			}
		}
	}

	g.finalize()
	return g, nil
}

func isSymmetric(kind string) bool {
	switch kind {
	case "script", "link", "include", "url", "view":
		return true
	}
	return false
}

func refWeight(kind string) float64 {
	switch kind {
	case "script", "link":
		return 5.0
	case "include", "url", "view", "autowired":
		return 4.0
	case "import":
		return 3.0
	case "type-use":
		return 2.5
	}
	return 1.0
}

func resolvePathRef(fromFile, rawTarget string, isCodeImport bool, g *Graph, byBase, byStem map[string][]int) []int {
	target := rawTarget
	if i := strings.IndexAny(target, "?#"); i >= 0 {
		target = target[:i]
	}
	target = strings.TrimSpace(strings.ReplaceAll(target, "\\", "/"))
	if target == "" {
		return nil
	}

	// np. "${ctx}/js/dashboardView.js" -> "/js/dashboardView.js"
	if idx := strings.LastIndex(target, "}"); idx >= 0 {
		target = strings.TrimSpace(target[idx+1:])
		if target == "" {
			return nil
		}
	}

	tryExact := func(p string) []int {
		if id, ok := g.FileId[p]; ok {
			return []int{id}
		}
		if isCodeImport && path.Ext(p) == "" {
			for _, ext := range []string{".js", ".ts", ".jsx", ".tsx", ".mjs", ".css", ".scss", "/index.js", "/index.ts", "/index.tsx"} {
				if id, ok := g.FileId[p+ext]; ok {
					return []int{id}
				}
			}
		}
		return nil
	}

	// 1. Ścieżka względna (./, ../ lub plik w tym samym katalogu)
	if !strings.HasPrefix(target, "/") {
		joined := path.Clean(path.Dir(fromFile) + "/" + target)
		if ids := tryExact(joined); len(ids) > 0 {
			return ids
		}
	}

	// 2. Dopasowanie po sufiksie ścieżki (np. /static/js/dashboard/index.js)
	cleanSuffix := strings.TrimLeft(strings.TrimPrefix(strings.TrimPrefix(target, "./"), "../"), "/")
	if strings.Contains(cleanSuffix, "/") {
		var suffixMatches []int
		for id, f := range g.Files {
			if f == cleanSuffix || strings.HasSuffix(f, "/"+cleanSuffix) {
				suffixMatches = append(suffixMatches, id)
				continue
			}
			if isCodeImport && path.Ext(cleanSuffix) == "" {
				for _, ext := range []string{".js", ".ts", ".jsx", ".tsx", ".mjs", ".css", ".scss", "/index.js", "/index.ts", "/index.tsx"} {
					cand := cleanSuffix + ext
					if f == cand || strings.HasSuffix(f, "/"+cand) {
						suffixMatches = append(suffixMatches, id)
						break
					}
				}
			}
		}
		if len(suffixMatches) > 0 {
			return suffixMatches
		}
	}

	// 3. Fallback po nazwie pliku / stemie
	base := path.Base(target)
	if ids := byBase[base]; len(ids) > 0 {
		return ids
	}
	if !strings.Contains(base, ".") {
		return byStem[base]
	}
	return nil
}

// resolveURL: dokładne dopasowanie, wildcard {id}, prefiks (>=2 segmenty) lub 1-segmentowy prefiks niegeneryczny.
func resolveURL(rawURL string, urlDecls map[string][]int) []int {
	u := rawURL
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	u = strings.TrimSpace(u)
	if u == "" {
		return nil
	}
	if !strings.HasPrefix(u, "/") {
		u = "/" + u
	}
	if len(u) > 1 {
		u = strings.TrimRight(u, "/")
	}

	if ids, ok := urlDecls[u]; ok {
		return ids
	}

	uParts := strings.Split(strings.Trim(u, "/"), "/")
	for decl, ids := range urlDecls {
		if !strings.Contains(decl, "{") {
			continue
		}
		pParts := strings.Split(strings.Trim(decl, "/"), "/")
		if len(pParts) != len(uParts) {
			continue
		}
		match := true
		for i := range pParts {
			if strings.HasPrefix(pParts[i], "{") && strings.HasSuffix(pParts[i], "}") {
				continue
			}
			if pParts[i] != uParts[i] {
				match = false
				break
			}
		}
		if match {
			return ids
		}
	}

	for cut := len(uParts) - 1; cut >= 2; cut-- {
		prefix := "/" + strings.Join(uParts[:cut], "/")
		if ids, ok := urlDecls[prefix]; ok {
			return ids
		}
	}

	if len(uParts) >= 1 && uParts[0] != "" && !isGenericURLPrefix(uParts[0]) {
		if ids, ok := urlDecls["/"+uParts[0]]; ok {
			return ids
		}
	}
	return nil
}

func isGenericURLPrefix(seg string) bool {
	switch strings.ToLower(seg) {
	case "api", "v1", "v2", "v3", "rest", "public", "private", "admin":
		return true
	}
	return false
}

type rawRef struct {
	Kind   string
	Target string
}

var (
	reScriptSrc = regexp.MustCompile(`<script[^>]+src=['"]([^'"]+)['"]`)
	reLinkHref  = regexp.MustCompile(`<link[^>]+href=['"]([^'"]+)['"]`)
	reInclude   = regexp.MustCompile(`<#(?:include|import)\s+['"]([^'"]+)['"]`)

	reJsImport  = regexp.MustCompile(`(?:(?:import|export)\s+(?:\{[^}]*\}|[^'"\n;]*?)\bfrom\s*|import\s*\(\s*|import\s+|require\s*\(\s*)['"]([^'"]+)['"]`)
	reJsFetch   = regexp.MustCompile(`(?:fetch\w*|axios\.(?:get|post|put|delete|patch))\(\s*['"\x60]([^'"\x60?${]+)`)
	reCssImport = regexp.MustCompile(`@import\s+(?:url\(\s*)?['"]([^'"]+)['"]`)

	reJavaPkg            = regexp.MustCompile(`(?m)^\s*package\s+([\w.]+)\s*;`)
	reJavaClassDecl      = regexp.MustCompile(`\b(?:class|interface|enum|record)\s+[A-Z]`)
	reMapping            = regexp.MustCompile(`@(?:Get|Post|Put|Delete|Patch|Request)Mapping(?:\(\s*([^)]*)\))?`)
	reMappingIgnoredAttr = regexp.MustCompile(`\b(?:produces|consumes|headers|params|name|method)\s*=\s*(?:\{[^}]*\}|"[^"]*"|'[^']*'|[A-Za-z0-9_.]+)`)
	reQuotedStrings      = regexp.MustCompile(`["']([^"']+)["']`)

	reAutowired      = regexp.MustCompile(`@(?:Autowired|Inject|Resource)\s+(?:private\s+|protected\s+|public\s+)?(?:final\s+)?([A-Z][A-Za-z0-9_]+)\s+`)
	reJavaField      = regexp.MustCompile(`(?:private|protected|public)\s+(?:static\s+)?(?:final\s+)?([A-Z][A-Za-z0-9_]+)\s+[a-zA-Z_]`)
	reJavaExtends    = regexp.MustCompile(`\b(?:extends|implements)\s+([^{;\n]+)`)
	reJavaNew        = regexp.MustCompile(`\bnew\s+([A-Z][A-Za-z0-9_]+)\s*[<(]`)
	reJavaGeneric    = regexp.MustCompile(`<([^<>\n;]+)>`)
	reUpperIdent     = regexp.MustCompile(`\b[A-Z][A-Za-z0-9_]+\b`)
	reJavaImport     = regexp.MustCompile(`(?m)^\s*import\s+(?:static\s+)?([\w.]+)\.([A-Z][A-Za-z0-9_*]+)\s*;`)
	reJavaViewReturn = regexp.MustCompile(`(?:return\s+|ModelAndView\s*\(\s*|setViewName\s*\(\s*)["']([a-zA-Z0-9_./:-]+)["']`)

	reGoImportBlock = regexp.MustCompile(`(?s)import\s*\((.*?)\)`)
	reGoImportLine  = regexp.MustCompile(`(?m)^\s*import\s+(?:[A-Za-z_][A-Za-z0-9_]*\s+)?["']([^"']+)["']`)
)

func extractGoImports(content string) []string {
	var imps []string
	for _, blk := range reGoImportBlock.FindAllStringSubmatch(content, -1) {
		for _, q := range reQuotedStrings.FindAllStringSubmatch(blk[1], -1) {
			imps = append(imps, q[1])
		}
	}
	for _, m := range reGoImportLine.FindAllStringSubmatch(content, -1) {
		imps = append(imps, m[1])
	}
	return imps
}

func extractJavaMappings(content string) []string {
	classEnd := len(content)
	if loc := reJavaClassDecl.FindStringIndex(content); loc != nil {
		classEnd = loc[0]
	}

	var classPrefixes []string
	for _, m := range reMapping.FindAllStringSubmatchIndex(content, -1) {
		if m[0] >= classEnd {
			break
		}
		args := ""
		if m[2] >= 0 && m[3] >= 0 {
			args = content[m[2]:m[3]]
		}
		classPrefixes = append(classPrefixes, extractMappingPaths(args)...)
	}

	var urls []string
	seen := map[string]bool{}
	addURL := func(u string) {
		if u == "" {
			return
		}
		if len(u) > 1 {
			u = strings.TrimRight(u, "/")
		}
		if !seen[u] {
			seen[u] = true
			urls = append(urls, u)
		}
		if idx := strings.Index(u, "{"); idx >= 0 {
			staticPrefix := strings.TrimRight(u[:idx], "/")
			parts := strings.Split(strings.Trim(staticPrefix, "/"), "/")
			if len(parts) >= 2 || (len(parts) == 1 && parts[0] != "" && !isGenericURLPrefix(parts[0])) {
				if !seen[staticPrefix] {
					seen[staticPrefix] = true
					urls = append(urls, staticPrefix)
				}
			}
		}
	}

	for _, p := range classPrefixes {
		if p != "" {
			addURL(joinURLPath("", p))
		}
	}
	if len(classPrefixes) == 0 {
		classPrefixes = []string{""}
	}

	for _, m := range reMapping.FindAllStringSubmatchIndex(content, -1) {
		if m[0] < classEnd {
			continue
		}
		args := ""
		if m[2] >= 0 && m[3] >= 0 {
			args = content[m[2]:m[3]]
		}
		methodPaths := extractMappingPaths(args)
		if len(methodPaths) == 0 {
			methodPaths = []string{""}
		}
		for _, cp := range classPrefixes {
			for _, mp := range methodPaths {
				addURL(joinURLPath(cp, mp))
			}
		}
	}
	return urls
}

func extractMappingPaths(args string) []string {
	cleaned := reMappingIgnoredAttr.ReplaceAllString(args, "")
	var paths []string
	for _, q := range reQuotedStrings.FindAllStringSubmatch(cleaned, -1) {
		paths = append(paths, q[1])
	}
	return paths
}

func joinURLPath(prefix, sub string) string {
	prefix = strings.TrimSpace(prefix)
	sub = strings.TrimSpace(sub)
	if prefix == "" && sub == "" {
		return ""
	}
	p := strings.TrimRight(prefix, "/")
	s := strings.TrimLeft(sub, "/")
	if p == "" {
		return "/" + s
	}
	if s == "" {
		return p
	}
	return p + "/" + s
}

func isCommonJavaLangType(name string) bool {
	switch name {
	case "String", "Object", "Class", "Void", "Boolean", "Byte", "Short",
		"Integer", "Long", "Float", "Double", "Character", "Number",
		"Math", "System", "Thread", "Runnable", "Callable",
		"Exception", "RuntimeException", "Throwable", "Error",
		"IllegalArgumentException", "IllegalStateException", "NullPointerException",
		"UnsupportedOperationException", "Override", "Deprecated", "SuppressWarnings",
		"StringBuilder", "StringBuffer", "Enum", "Iterable", "Comparable":
		return true
	}
	return false
}
