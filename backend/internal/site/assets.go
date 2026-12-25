package site

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"openlitfass/backend/internal/instance"
)

// Asset names: the built pages load their scripts and style sheets under a
// name with a hash of the content (css/style.0123456789.css), so that a page
// is never combined with a file of another build from a cache (#457). The
// files are also published under their plain names, for the pages an instance
// brings itself; the bundles, new with the hashes, only under their hashed
// names.
//
// The files of the previous build are not kept: a page and the files it names
// are fetched together, so a cached page finds them in the same cache.
//
// Unbundled (SiteOptions.Unbundled) the modules import each other by their
// plain names, so only the style sheets and the classic scripts are hashed.

// assetName puts the hash of content before the extension of name.
func assetName(name string, content []byte) string {
	sum := sha256.Sum256(content)
	ext := path.Ext(name)
	return strings.TrimSuffix(name, ext) + "." + hex.EncodeToString(sum[:5]) + ext
}

// asset is the name under which the pages load a file, relative to the site
// root.
func (b *builder) asset(name string) string {
	if hashed, ok := b.assets[name]; ok {
		return hashed
	}
	return name
}

// addAsset writes content and, with one, its source map under the hashed form
// of name, and remembers that name.
func (b *builder) addAsset(name string, content, sourceMap []byte) error {
	hashed := assetName(name, content)
	file := filepath.Join(b.out, filepath.FromSlash(hashed))
	if sourceMap != nil {
		content = bytes.Replace(content, []byte("sourceMappingURL="+path.Base(name)+".map"), []byte("sourceMappingURL="+path.Base(hashed)+".map"), 1)
		if err := os.WriteFile(file+".map", sourceMap, 0o644); err != nil { //nolint:gosec // published file
			return err
		}
	}
	if err := os.WriteFile(file, content, 0o644); err != nil { //nolint:gosec // published file
		return err
	}
	b.assets[name] = hashed
	return nil
}

// hashAssets gives the style sheets and the classic scripts their hashed
// names. It runs after the bundles, which have minified the style sheets.
func (b *builder) hashAssets() error {
	names, err := b.styleSheets()
	if err != nil {
		return err
	}
	names = append(names, instance.ThemeFile, "js/theme-init.js")
	if len(b.langs) > 1 {
		names = append(names, languageScript, errorScript)
	}
	if len(rewritesOf(b.langs)) > 0 {
		names = append(names, redirectScript)
	}
	for _, name := range names {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		file := filepath.Join(b.out, filepath.FromSlash(name))
		content, err := os.ReadFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue // an older or customised web dir
		}
		if err != nil {
			return err
		}
		sourceMap, err := os.ReadFile(file + ".map")
		if errors.Is(err, fs.ErrNotExist) {
			sourceMap = nil
		} else if err != nil {
			return err
		}
		if err := b.addAsset(name, content, sourceMap); err != nil {
			return err
		}
	}
	return nil
}
