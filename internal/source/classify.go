package source

import (
	"path/filepath"
	"strings"
)

type FileRole int

const (
	RoleImpl FileRole = iota
	RoleTest
	RoleDTO
	RolePageObject
	RoleContract
	RoleConfig
)

// Waga nakładana na końcowy score kandydata.
// Im "dalszy" semantycznie plik, tym niżej.
func roleWeight(r FileRole) float64 {
	switch r {
	case RoleTest:
		return 0.25
	case RoleDTO:
		return 0.30
	case RolePageObject:
		return 0.35
	case RoleContract:
		return 0.50
	case RoleConfig:
		return 0.85
	default: // RoleImpl
		return 1.0
	}
}

func ClassifyRole(path string) FileRole {
	p := filepath.ToSlash(path)
	base := filepath.Base(p)
	lower := strings.ToLower(base)

	// Testy — po nazwie pliku
	if strings.HasSuffix(base, "Test.java") ||
		strings.HasSuffix(base, "IT.java") ||
		strings.HasSuffix(base, "Tests.java") ||
		strings.HasSuffix(lower, ".test.js") ||
		strings.HasSuffix(lower, ".spec.js") ||
		strings.HasSuffix(lower, ".test.ts") ||
		strings.HasSuffix(lower, ".spec.ts") ||
		strings.HasSuffix(lower, "_test.go") {
		return RoleTest
	}
	// Testy — po katalogu
	for _, seg := range strings.Split(p, "/") {
		switch seg {
		case "test", "tests", "e2e", "__tests__", "spec":
			return RoleTest
		}
	}

	// Page objecty E2E
	if strings.HasSuffix(base, "Page.java") ||
		strings.HasSuffix(base, "Page.js") ||
		strings.HasSuffix(base, "Page.ts") {
		return RolePageObject
	}

	// DTO / kontrakty danych
	if strings.HasSuffix(base, "Dto.java") ||
		strings.HasSuffix(base, "DTO.java") ||
		strings.HasSuffix(base, "Request.java") ||
		strings.HasSuffix(base, "Response.java") ||
		strings.HasSuffix(base, "Payload.java") ||
		strings.HasSuffix(base, "Record.java") {
		return RoleDTO
	}

	// Konfiguracja / zasoby statyczne
	switch strings.ToLower(filepath.Ext(base)) {
	case ".css", ".scss", ".ftl", ".html", ".yml", ".yaml", ".properties":
		return RoleConfig
	}

	return RoleImpl
}
