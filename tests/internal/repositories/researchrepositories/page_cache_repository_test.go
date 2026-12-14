package researchrepositories_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	researchrepositories "harness_cli/internal/repositories/researchrepositories"

	"harness_cli/internal/storage"
)

// pageCacheExpectedFileName returns research/pages/<sha256 of key>.txt, computed independently of the code.
func pageCacheExpectedFileName(normalisedURL string) string {
	digest := sha256.Sum256([]byte(normalisedURL))
	return "research/pages/" + hex.EncodeToString(digest[:]) + ".txt"
}

// T14
func TestPageCacheSavesAndFindsTextByNormalisedURL(t *testing.T) {
	t.Run("file names use the normalised URL", func(t *testing.T) {
		testCases := []struct {
			name          string
			pageURL       string
			normalisedURL string
		}{
			{"spec example", "https://Support.Google.com:443/a/answer/81126#x", "https://support.google.com/a/answer/81126"},
			{"already normal", "https://support.google.com/a/answer/81126", "https://support.google.com/a/answer/81126"},
			{"fragment dropped", "https://support.google.com/a/answer/81126#frag", "https://support.google.com/a/answer/81126"},
			{"http default port dropped", "HTTP://Example.com:80/p?q=1", "http://example.com/p?q=1"},
			{"other port kept", "https://example.com:8443/p", "https://example.com:8443/p"},
			{"query kept as is", "https://example.com/search?b=2&a=1", "https://example.com/search?b=2&a=1"},
			{"unparsable URL hashed as given", "http://[bad", "http://[bad"},
		}
		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				fileName := researchrepositories.PageCacheFileName(testCase.pageURL)

				if fileName != pageCacheExpectedFileName(testCase.normalisedURL) {
					t.Errorf("expected %s, got %s", pageCacheExpectedFileName(testCase.normalisedURL), fileName)
				}
			})
		}
	})

	t.Run("URLs that differ in meaning get different files", func(t *testing.T) {
		differentPairs := [][2]string{
			{"https://example.com/p?q=1", "https://example.com/p?q=2"},
			{"https://example.com/p", "https://example.com/p/"},
			{"http://example.com/p", "https://example.com/p"},
			{"https://example.com:8443/p", "https://example.com/p"},
		}
		for _, pair := range differentPairs {
			if researchrepositories.PageCacheFileName(pair[0]) == researchrepositories.PageCacheFileName(pair[1]) {
				t.Errorf("expected %s and %s to have different cache files", pair[0], pair[1])
			}
		}
	})

	t.Run("save then find on a memory store", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		repository := researchrepositories.NewPageCacheRepository(fileStore)
		pageText := "Bulk senders must\none-click unsubscribe é\n"

		saveError := repository.SavePageText("https://Support.Google.com/a/answer/81126", pageText)
		foundText, findError := repository.FindPageText("https://support.google.com:443/a/answer/81126#frag")

		if saveError != nil || findError != nil {
			t.Fatalf("expected save and find to succeed, got %v and %v", saveError, findError)
		}
		if foundText != pageText {
			t.Errorf("expected %q, got %q", pageText, foundText)
		}
		storedText := readStoredText(t, fileStore, pageCacheExpectedFileName("https://support.google.com/a/answer/81126"))
		if storedText != pageText {
			t.Errorf("expected the file to hold exactly the text, got %q", storedText)
		}
		if researchrepositories.PageCacheDirectory != "research/pages" {
			t.Errorf("expected the cache folder research/pages, got %q", researchrepositories.PageCacheDirectory)
		}
	})

	t.Run("a missing page matches fs.ErrNotExist", func(t *testing.T) {
		repository := researchrepositories.NewPageCacheRepository(storage.NewMemoryFileStore())

		_, err := repository.FindPageText("https://example.com/never-saved")

		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected fs.ErrNotExist, got %v", err)
		}
	})

	t.Run("a local store in a folder with spaces", func(t *testing.T) {
		forgeDirectory := filepath.Join(t.TempDir(), "my forge dir")
		repository := researchrepositories.NewPageCacheRepository(storage.NewLocalFileStore(forgeDirectory))

		saveError := repository.SavePageText("https://example.com/page", "local text")
		foundText, findError := repository.FindPageText("https://example.com/page")

		if saveError != nil || findError != nil {
			t.Fatalf("expected save and find to succeed, got %v and %v", saveError, findError)
		}
		if foundText != "local text" {
			t.Errorf("expected local text, got %q", foundText)
		}
		onDiskPath := filepath.Join(forgeDirectory, filepath.FromSlash(pageCacheExpectedFileName("https://example.com/page")))
		if _, err := os.Stat(onDiskPath); err != nil {
			t.Errorf("expected the cache file at %s, got %v", onDiskPath, err)
		}
	})

	t.Run("a failing store returns the raw error", func(t *testing.T) {
		repository := researchrepositories.NewPageCacheRepository(writeFailingFileStore{storage.NewMemoryFileStore()})

		err := repository.SavePageText("https://example.com/page", "text")

		if err == nil {
			t.Fatal("expected the write error to be returned")
		}
	})
}

// T14 (review F04): the final URL is cached beside the text, so a rerun applies the primary-https rule the same way.
func TestPageCacheSavesAndFindsTheFinalURLBesideTheText(t *testing.T) {
	t.Run("save then find by the normalised URL", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		repository := researchrepositories.NewPageCacheRepository(fileStore)
		finalURL := "http://support.google.com/a/answer/81126"

		saveError := repository.SavePageFinalURL("https://Support.Google.com/a/answer/81126", finalURL)
		foundURL, findError := repository.FindPageFinalURL("https://support.google.com:443/a/answer/81126#frag")

		if saveError != nil || findError != nil {
			t.Fatalf("expected save and find to succeed, got %v and %v", saveError, findError)
		}
		if foundURL != finalURL {
			t.Errorf("expected %q, got %q", finalURL, foundURL)
		}
		digest := sha256.Sum256([]byte("https://support.google.com/a/answer/81126"))
		expectedFileName := "research/pages/" + hex.EncodeToString(digest[:]) + ".url"
		if researchrepositories.PageCacheFinalURLFileName("https://support.google.com/a/answer/81126") != expectedFileName {
			t.Errorf("expected %s, got %s", expectedFileName, researchrepositories.PageCacheFinalURLFileName("https://support.google.com/a/answer/81126"))
		}
		if storedURL := readStoredText(t, fileStore, expectedFileName); storedURL != finalURL {
			t.Errorf("expected the file to hold exactly the final URL, got %q", storedURL)
		}
	})

	t.Run("a missing final URL matches fs.ErrNotExist", func(t *testing.T) {
		repository := researchrepositories.NewPageCacheRepository(storage.NewMemoryFileStore())

		_, err := repository.FindPageFinalURL("https://example.com/never-saved")

		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected fs.ErrNotExist, got %v", err)
		}
	})

	t.Run("a failing store returns the raw error", func(t *testing.T) {
		repository := researchrepositories.NewPageCacheRepository(writeFailingFileStore{storage.NewMemoryFileStore()})

		err := repository.SavePageFinalURL("https://example.com/page", "https://example.com/page")

		if err == nil {
			t.Fatal("expected the write error to be returned")
		}
	})
}
