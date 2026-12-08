package tokenize

import (
	"strings"
	"unicode"
)

func Tokenize(content string) []string {
	var tokens []string
	rawFields := strings.FieldsFunc(content, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
	for _, field := range rawFields {
		for _, word := range SplitCamelCase(field) {
			word = strings.ToLower(word)
			if len(word) > 1 && !IsNumber(word) {
				tokens = append(tokens, word)
			}
		}
	}
	return tokens
}

func SplitCamelCase(s string) []string {
	var words []string
	var current []rune
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if unicode.IsUpper(r) && len(current) > 0 {
			prev := runes[i-1]
			if unicode.IsLower(prev) {
				words = append(words, string(current))
				current = nil
			} else if i+1 < len(runes) && unicode.IsLower(runes[i+1]) {
				words = append(words, string(current))
				current = nil
			}
		}
		current = append(current, r)
	}
	if len(current) > 0 {
		words = append(words, string(current))
	}
	return words
}

func IsNumber(s string) bool {
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}
