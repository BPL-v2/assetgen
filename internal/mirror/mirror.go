// Package mirror compares and synchronises a freshly generated directory with a target's output directory.
package mirror

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// Change is one file that differs between the generated and the output directory.
type Change struct {
	Path string // slash-separated, relative to the directory root
	Kind Kind
}

type Kind string

const (
	Added    Kind = "added"    // generated, missing in output
	Modified Kind = "modified" // content differs
	Removed  Kind = "removed"  // in output, no longer generated
)

// Diff lists the changes needed to make dst identical to src. A missing dst counts as empty.
func Diff(src, dst string) ([]Change, error) {
	srcFiles, err := listFiles(src)
	if err != nil {
		return nil, err
	}
	dstFiles, err := listFiles(dst)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}

	var changes []Change
	for rel := range srcFiles {
		if !dstFiles[rel] {
			changes = append(changes, Change{rel, Added})
			continue
		}
		same, err := sameContent(filepath.Join(src, rel), filepath.Join(dst, rel))
		if err != nil {
			return nil, err
		}
		if !same {
			changes = append(changes, Change{rel, Modified})
		}
	}
	for rel := range dstFiles {
		if !srcFiles[rel] {
			changes = append(changes, Change{rel, Removed})
		}
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes, nil
}

// Apply makes dst identical to src and returns what it changed. Unchanged files are not rewritten,
// so their timestamps stay put.
func Apply(src, dst string) ([]Change, error) {
	changes, err := Diff(src, dst)
	if err != nil {
		return nil, err
	}
	for _, c := range changes {
		target := filepath.Join(dst, filepath.FromSlash(c.Path))
		switch c.Kind {
		case Added, Modified:
			data, err := os.ReadFile(filepath.Join(src, filepath.FromSlash(c.Path)))
			if err != nil {
				return nil, err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(target, data, 0o644); err != nil {
				return nil, err
			}
		case Removed:
			if err := os.Remove(target); err != nil {
				return nil, err
			}
			removeEmptyParents(filepath.Dir(target), dst)
		}
	}
	return changes, nil
}

func listFiles(root string) (map[string]bool, error) {
	files := map[string]bool{}
	if _, err := os.Stat(root); err != nil {
		return files, err
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = true
		return nil
	})
	return files, err
}

func sameContent(a, b string) (bool, error) {
	ia, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	ib, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	if ia.Size() != ib.Size() {
		return false, nil
	}
	da, err := os.ReadFile(a)
	if err != nil {
		return false, err
	}
	db, err := os.ReadFile(b)
	if err != nil {
		return false, err
	}
	return bytes.Equal(da, db), nil
}

// removeEmptyParents deletes dir and its parents up to (not including) root while they are empty.
func removeEmptyParents(dir, root string) {
	root = filepath.Clean(root)
	for dir = filepath.Clean(dir); dir != root && len(dir) > len(root); dir = filepath.Dir(dir) {
		if os.Remove(dir) != nil { // fails when not empty
			return
		}
	}
}
