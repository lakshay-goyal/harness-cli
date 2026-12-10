package researchrepositories

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/url"
	"strings"

	"harness_cli/internal/storage"
)

// PageCacheDirectory is where extracted page text is cached, relative to the forge folder (spec S31 §4.11).
const PageCacheDirectory = "research/pages"

// pageCacheFileExtension is the extension of one cached page.
const pageCacheFileExtension = ".txt"

// pageCacheFinalURLExtension is the extension of the file that holds the URL a cached page was finally
// fetched from, after redirects.
const pageCacheFinalURLExtension = ".url"

// The default ports dropped from a URL before it becomes a cache key.
const (
	pageCacheDefaultHTTPPort  = "80"
	pageCacheDefaultHTTPSPort = "443"
)

// PageCacheRepository loads and saves extracted page text and the URL each page was finally fetched from.
// Nothing else.
type PageCacheRepository interface {
	// FindPageText returns the cached text. The error matches fs.ErrNotExist when the page is not cached.
	FindPageText(pageURL string) (string, error)
	// SavePageText caches the text of one page, replacing any older copy.
	SavePageText(pageURL string, text string) error
	// FindPageFinalURL returns the URL the cached page was finally fetched from. The error matches
	// fs.ErrNotExist when none was saved.
	FindPageFinalURL(pageURL string) (string, error)
	// SavePageFinalURL records the URL the page was finally fetched from, after redirects, beside its text.
	SavePageFinalURL(pageURL string, finalURL string) error
}

type pageCacheRepository struct {
	fileStore storage.FileStore
}

// NewPageCacheRepository creates a PageCacheRepository on top of any FileStore.
func NewPageCacheRepository(forgeFileStore storage.FileStore) PageCacheRepository {
	return &pageCacheRepository{fileStore: forgeFileStore}
}

// FindPageText reads the cached text of a page.
func (repository *pageCacheRepository) FindPageText(pageURL string) (string, error) {
	data, err := repository.fileStore.ReadFile(PageCacheFileName(pageURL))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// SavePageText writes exactly the text, atomically through the FileStore.
func (repository *pageCacheRepository) SavePageText(pageURL string, text string) error {
	return repository.fileStore.WriteFile(PageCacheFileName(pageURL), []byte(text))
}

// FindPageFinalURL reads the final URL saved beside a cached page.
func (repository *pageCacheRepository) FindPageFinalURL(pageURL string) (string, error) {
	data, err := repository.fileStore.ReadFile(PageCacheFinalURLFileName(pageURL))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// SavePageFinalURL writes exactly the final URL, atomically through the FileStore.
func (repository *pageCacheRepository) SavePageFinalURL(pageURL string, finalURL string) error {
	return repository.fileStore.WriteFile(PageCacheFinalURLFileName(pageURL), []byte(finalURL))
}

// PageCacheFileName returns "research/pages/<64 lowercase hex>.txt" for the normalised URL.
func PageCacheFileName(pageURL string) string {
	return pageCacheBaseName(pageURL) + pageCacheFileExtension
}

// PageCacheFinalURLFileName returns "research/pages/<64 lowercase hex>.url" for the normalised URL: the file
// beside the page text that holds the URL the page was finally fetched from.
func PageCacheFinalURLFileName(pageURL string) string {
	return pageCacheBaseName(pageURL) + pageCacheFinalURLExtension
}

// pageCacheBaseName returns "research/pages/<sha256 of the normalised URL>", without an extension.
func pageCacheBaseName(pageURL string) string {
	digest := sha256.Sum256([]byte(normalizePageCacheURL(pageURL)))
	return PageCacheDirectory + "/" + hex.EncodeToString(digest[:])
}

// normalizePageCacheURL lower-cases the scheme and host and drops the fragment and a default port; the path
// and query stay as they are. An unparsable URL is used as given.
func normalizePageCacheURL(pageURL string) string {
	parsedURL, err := url.Parse(pageURL)
	if err != nil {
		return pageURL
	}
	parsedURL.Scheme = strings.ToLower(parsedURL.Scheme)
	parsedURL.Host = normalizedCacheHost(parsedURL)
	parsedURL.Fragment = ""
	parsedURL.RawFragment = ""
	return parsedURL.String()
}

// normalizedCacheHost returns the lower-case host, with the port only when it is not the scheme's default.
func normalizedCacheHost(parsedURL *url.URL) string {
	hostName := strings.ToLower(parsedURL.Hostname())
	port := parsedURL.Port()
	isDefaultPort := (parsedURL.Scheme == "http" && port == pageCacheDefaultHTTPPort) || (parsedURL.Scheme == "https" && port == pageCacheDefaultHTTPSPort)
	if port != "" && !isDefaultPort {
		return net.JoinHostPort(hostName, port)
	}
	if strings.Contains(hostName, ":") {
		return "[" + hostName + "]"
	}
	return hostName
}
