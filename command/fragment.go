// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/blairham/kind-fragments/internal/manifest"
)

// readDir reads a fragment's files from its directory: every regular file,
// by slash path, skipping dot-files and dot-directories (.git).
func readDir(dir string) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if rel != "." && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(p) //nolint:gosec // the author's own fragment
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = b
		return nil
	})
	return files, err
}

// pack is the fragment's files as the registry stores its layer: a tar
// whose bytes depend on nothing but the files, sorted, with no times,
// owners or modes of their own, so packing twice publishes one digest.
func pack(files map[string][]byte) ([]byte, error) {
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		h := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(files[name])), Typeflag: tar.TypeReg, Format: tar.FormatPAX}
		if err := tw.WriteHeader(h); err != nil {
			return nil, err
		}
		if _, err := tw.Write(files[name]); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// publishFlags are the -requires-fragment flags `plugin-registry publish
// fragment` needs for m, so the registry's config and fragment.yml agree.
func publishFlags(m manifest.Manifest) []string {
	flags := make([]string, 0, len(m.Requires))
	for _, n := range slices.Sorted(maps.Keys(m.Requires)) {
		r := m.Requires[n]
		flags = append(flags, fmt.Sprintf("-requires-fragment=%s=%s@%s", n, r.From, r.Version))
	}
	return flags
}

// load reads and checks the fragment in dir.
func load(dir string) (*manifest.Fragment, error) {
	files, err := readDir(dir)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, errors.New(dir + " holds no files")
	}
	return manifest.FromFiles(files)
}
