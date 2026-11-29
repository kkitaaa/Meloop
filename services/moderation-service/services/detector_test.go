package services

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTermDetectorLoadsAndNormalizesConfiguredTerms(t *testing.T) {
	path := filepath.Join(t.TempDir(), "terms.yml")
	require.NoError(t, os.WriteFile(path, []byte("spam:\n  - \"c0ntaaacto\"\n"), 0600))
	detector, err := NewTermDetector(path)
	require.NoError(t, err)
	flagged, category := detector.Analyze("Este es un C0NNNTAAAACTO sospechoso")
	require.True(t, flagged)
	require.Equal(t, "spam", category)
	flagged, category = detector.Analyze("contenido normal")
	require.False(t, flagged)
	require.Empty(t, category)
}

func TestTermDetectorReportsReadAndYAMLFailures(t *testing.T) {
	_, err := NewTermDetector(filepath.Join(t.TempDir(), "missing.yml"))
	require.Error(t, err)
	path := filepath.Join(t.TempDir(), "broken.yml")
	require.NoError(t, os.WriteFile(path, []byte("not: [valid"), 0600))
	_, err = NewTermDetector(path)
	require.Error(t, err)
}

func TestNormalizeTextRemovesAccentsAndCollapsesRepeatedLetters(t *testing.T) {
	require.Equal(t, "spam", normalizeText("SPAAAAM"))
	require.Equal(t, "contacto", normalizeText("c0ntááááááááácto"))
}
