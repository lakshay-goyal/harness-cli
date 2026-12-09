package repositories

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

// The default ports dropped from a URL before it becomes a cache key.
const (
	pageCacheDefaultHTTPPort  = "80"
	pageCacheDefaultHTTPSPort = "443"
)

// PageCacheRepository loads and saves extracted page text. Nothing else.
type PageCacheRepository interface {
	// FindPageText returns the cached text. The error matches fs.ErrNotExist when the page is not cached.
	FindPageText(pageURL string) (string, error)
	// SavePageText caches the text of one page, replacing any older copy.
	SavePageText(pageURL string, text string) error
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

// PageCacheFileName returns "research/pages/<64 lowercase hex>.txt" for the normalised URL.
func PageCacheFileName(pageURL string) string {
	digest := sha256.Sum256([]byte(normalizePageCacheURL(pageURL)))
	return PageCacheDirectory + "/" + hex.EncodeToString(digest[:]) + pageCacheFileExtension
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
