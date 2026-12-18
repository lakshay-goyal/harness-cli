package researchrepositories

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/url"
	"strings"

	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

// PageCacheDirectory is where extracted page text is cached, relative to the forge folder (spec S31 §4.11).
// It sits under cache/, which can be deleted at any time.
const PageCacheDirectory = "cache/pages"

// legacyPageCacheDirectory is the old research/pages path, still read for two releases.
const legacyPageCacheDirectory = "research/pages"

// pageCacheFileExtension is the extension of one cached page.
const pageCacheFileExtension = ".txt"

// pageCacheFinalURLExtension is the extension of the file that holds the URL a cached page was finally
// fetched from, after redirects.
const pageCacheFinalURLExtension = ".url"

// pageCacheMetadataExtension is the extension of the optional page title and heading links file.
const pageCacheMetadataExtension = ".meta.json"

// The default ports dropped from a URL before it becomes a cache key.
const (
	pageCacheDefaultHTTPPort  = "80"
	pageCacheDefaultHTTPSPort = "443"
)

type pageCacheRepository struct {
	fileStore types.FileStore
}

// NewPageCacheRepository creates a PageCacheRepository on top of any FileStore.
func NewPageCacheRepository(forgeFileStore types.FileStore) types.PageCacheRepository {
	return &pageCacheRepository{fileStore: forgeFileStore}
}

// FindPageText reads the cached text of a page.
func (repository *pageCacheRepository) FindPageText(pageURL string) (string, error) {
	data, _, err := sharedrepositories.ReadFileNewThenOld(repository.fileStore,
		PageCacheFileName(pageURL), legacyPageCacheFileName(pageURL, pageCacheFileExtension))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// SavePageText writes exactly the text, atomically through the FileStore.
func (repository *pageCacheRepository) SavePageText(pageURL string, text string) error {
	if err := sharedrepositories.AddForgeGitignoreLine(repository.fileStore, "cache/"); err != nil {
		return err
	}
	return repository.fileStore.WriteFile(PageCacheFileName(pageURL), []byte(text))
}

// FindPageFinalURL reads the final URL saved beside a cached page.
func (repository *pageCacheRepository) FindPageFinalURL(pageURL string) (string, error) {
	data, _, err := sharedrepositories.ReadFileNewThenOld(repository.fileStore,
		PageCacheFinalURLFileName(pageURL), legacyPageCacheFileName(pageURL, pageCacheFinalURLExtension))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// SavePageFinalURL writes exactly the final URL, atomically through the FileStore.
func (repository *pageCacheRepository) SavePageFinalURL(pageURL string, finalURL string) error {
	if err := sharedrepositories.AddForgeGitignoreLine(repository.fileStore, "cache/"); err != nil {
		return err
	}
	return repository.fileStore.WriteFile(PageCacheFinalURLFileName(pageURL), []byte(finalURL))
}

// FindPageMetadata reads the saved title, extractor and heading links of a page.
func (repository *pageCacheRepository) FindPageMetadata(pageURL string) (types.PageCacheMetadata, bool, error) {
	data, err := repository.fileStore.ReadFile(PageCacheMetadataFileName(pageURL))
	if errors.Is(err, fs.ErrNotExist) {
		return types.PageCacheMetadata{}, false, nil
	}
	if err != nil {
		return types.PageCacheMetadata{}, false, err
	}
	var metadata types.PageCacheMetadata
	if err := json.Unmarshal(data, &metadata); err != nil {
		return types.PageCacheMetadata{}, false, nil //nolint:nilerr // corrupt cache metadata is a cache miss, not a read failure
	}
	return metadata, true, nil
}

// SavePageMetadata writes the metadata as JSON in one atomic write and keeps cache/ out of git.
func (repository *pageCacheRepository) SavePageMetadata(pageURL string, metadata types.PageCacheMetadata) error {
	if err := sharedrepositories.AddForgeGitignoreLine(repository.fileStore, "cache/"); err != nil {
		return err
	}
	data, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(PageCacheMetadataFileName(pageURL), data)
}

// PageCacheMetadataFileName returns "cache/pages/<64 hex>.meta.json" for the normalised URL.
func PageCacheMetadataFileName(pageURL string) string {
	return pageCacheBaseName(pageURL) + pageCacheMetadataExtension
}

// PageCacheFileName returns "cache/pages/<64 lowercase hex>.txt" for the normalised URL.
func PageCacheFileName(pageURL string) string {
	return pageCacheBaseName(pageURL) + pageCacheFileExtension
}

// PageCacheFinalURLFileName returns "cache/pages/<64 lowercase hex>.url" for the normalised URL: the file
// beside the page text that holds the URL the page was finally fetched from.
func PageCacheFinalURLFileName(pageURL string) string {
	return pageCacheBaseName(pageURL) + pageCacheFinalURLExtension
}

// pageCacheBaseName returns "cache/pages/<sha256 of the normalised URL>", without an extension.
func pageCacheBaseName(pageURL string) string {
	return pageCacheDirectoryBaseName(PageCacheDirectory, pageURL)
}

// legacyPageCacheFileName returns the old research/pages path of one page file.
func legacyPageCacheFileName(pageURL string, extension string) string {
	return pageCacheDirectoryBaseName(legacyPageCacheDirectory, pageURL) + extension
}

// pageCacheDirectoryBaseName hashes the normalised URL under directory.
func pageCacheDirectoryBaseName(directory string, pageURL string) string {
	digest := sha256.Sum256([]byte(normalizePageCacheURL(pageURL)))
	return directory + "/" + hex.EncodeToString(digest[:])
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
