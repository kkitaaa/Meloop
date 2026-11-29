package services

import (
	"os"
	"strings"

	"golang.org/x/text/unicode/norm"
	"gopkg.in/yaml.v3"
)

// Detector permite conectar un modelo de ML en el futuro; por ahora usa términos configurados.
type Detector interface {
	Analyze(text string) (flagged bool, category string)
}

type TermDetector struct{ terms map[string][]string }

func NewTermDetector(path string) (*TermDetector, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var configured map[string][]string
	if err := yaml.Unmarshal(data, &configured); err != nil {
		return nil, err
	}
	d := &TermDetector{terms: make(map[string][]string, len(configured))}
	for category, terms := range configured {
		for _, term := range terms {
			d.terms[category] = append(d.terms[category], normalizeText(term))
		}
	}
	return d, nil
}

func normalizeText(value string) string {
	value = strings.ToLower(norm.NFD.String(value))
	var plain strings.Builder
	for _, r := range value {
		if norm.NFD.PropertiesString(string(r)).CCC() == 0 {
			plain.WriteRune(r)
		}
	}
	value = strings.NewReplacer("4", "a", "0", "o").Replace(plain.String())
	var collapsed strings.Builder
	var previous rune
	for _, current := range value {
		if current != previous {
			collapsed.WriteRune(current)
			previous = current
		}
	}
	return collapsed.String()
}

func (d *TermDetector) Analyze(text string) (bool, string) {
	normalized := normalizeText(text)
	for category, terms := range d.terms {
		for _, term := range terms {
			if term != "" && strings.Contains(normalized, term) {
				return true, category
			}
		}
	}
	return false, ""
}
