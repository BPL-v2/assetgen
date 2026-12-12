package trees

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type treeRepo struct {
	GithubRepo string // owner/repo
	SaveDir    string
	// AllTags keeps patch releases too; otherwise only x.y.0 tags (league launches) are downloaded.
	AllTags bool
}

var treeRepos = []treeRepo{
	{GithubRepo: "grindinggear/atlastree-export", SaveDir: "atlastree"},
	{GithubRepo: "grindinggear/skilltree-export", SaveDir: "skilltree"},
	{GithubRepo: "grindinggear/poe2-skilltree-export", SaveDir: "poe2skilltree", AllTags: true},
}

var httpClient = &http.Client{Timeout: 5 * time.Minute}

type downloadJob struct {
	repo     treeRepo
	dir      string // absolute save dir: cacheDir/repo.SaveDir
	tag      string
	sha      string
	cleanTag string
}

// DownloadAllTrees downloads data files for every tag of every repo not yet in cacheDir, using
// `workers` parallel downloads.
func DownloadAllTrees(cacheDir string, workers int, logw io.Writer) error {
	var jobs []downloadJob
	for _, repo := range treeRepos {
		dir := filepath.Join(cacheDir, repo.SaveDir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		tags, err := listRemoteTags(repo.GithubRepo)
		if err != nil {
			return fmt.Errorf("listing tags for %s: %w", repo.GithubRepo, err)
		}
		seen := make(map[string]bool)
		for _, tag := range tags {
			cleanTag, ok := cleanTagName(tag.Name, repo.AllTags)
			if !ok || seen[cleanTag] {
				continue
			}
			seen[cleanTag] = true
			if alreadyDownloaded(dir, cleanTag, tag.SHA) {
				continue
			}
			jobs = append(jobs, downloadJob{repo: repo, dir: dir, tag: tag.Name, sha: tag.SHA, cleanTag: cleanTag})
		}
	}

	if len(jobs) == 0 {
		fmt.Fprintln(logw, "all trees up to date")
		return nil
	}
	fmt.Fprintf(logw, "downloading %d trees with %d workers\n", len(jobs), workers)

	jobCh := make(chan downloadJob)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var failed []string
	for range max(workers, 1) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobCh {
				out, err := downloadTag(job)
				mu.Lock()
				if err != nil {
					failed = append(failed, fmt.Sprintf("%s@%s: %v", job.repo.GithubRepo, job.tag, err))
					fmt.Fprintf(logw, "  FAILED %s@%s: %v\n", job.repo.GithubRepo, job.tag, err)
				} else if out != "" {
					fmt.Fprintf(logw, "  %s@%s -> %s\n", job.repo.GithubRepo, job.tag, out)
				} else {
					fmt.Fprintf(logw, "  %s@%s has no data file, skipped\n", job.repo.GithubRepo, job.tag)
				}
				mu.Unlock()
			}
		}()
	}
	for _, job := range jobs {
		jobCh <- job
	}
	close(jobCh)
	wg.Wait()

	if len(failed) > 0 {
		return fmt.Errorf("%d downloads failed:\n%s", len(failed), strings.Join(failed, "\n"))
	}
	return nil
}

// cleanTagName drops "-atlas" and a trailing ".0" ("3.25.0-atlas" -> "3.25"). Unless allTags is set,
// tags not ending in "0" (patch releases) are rejected.
func cleanTagName(tag string, allTags bool) (string, bool) {
	clean := strings.Replace(tag, "-atlas", "", 1)
	if !allTags && !strings.HasSuffix(clean, "0") {
		return "", false
	}
	return strings.TrimSuffix(clean, ".0"), true
}

// alreadyDownloaded reports whether the cached download of cleanTag was made from the tag's current
// ref. The ref is recorded in <cleanTag>.sha, so a tag that upstream moves gets downloaded again, and
// caches from before refs were recorded are refreshed once.
func alreadyDownloaded(dir, cleanTag, sha string) bool {
	recorded, err := os.ReadFile(shaFile(dir, cleanTag))
	return err == nil && strings.TrimSpace(string(recorded)) == sha
}

func shaFile(dir, cleanTag string) string { return filepath.Join(dir, cleanTag+".sha") }

type remoteTag struct {
	Name string
	SHA  string // the ref's object id: the tag object for annotated tags, else the commit
}

// listRemoteTags lists tags via git's smart HTTP protocol (same as `git ls-remote --tags --refs`),
// sorted by version.
func listRemoteTags(githubRepo string) ([]remoteTag, error) {
	url := fmt.Sprintf("https://github.com/%s.git/info/refs?service=git-upload-pack", githubRepo)
	resp, err := httpClient.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %s", resp.Status)
	}

	var tags []remoteTag
	r := bufio.NewReader(resp.Body)
	for {
		var lenHex [4]byte
		if _, err := io.ReadFull(r, lenHex[:]); err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}
		n, err := strconv.ParseUint(string(lenHex[:]), 16, 16)
		if err != nil {
			return nil, fmt.Errorf("bad pkt-line length %q", lenHex)
		}
		if n == 0 { // flush packet
			continue
		}
		line := make([]byte, n-4)
		if _, err := io.ReadFull(r, line); err != nil {
			return nil, err
		}
		s := strings.TrimRight(string(line), "\n")
		if i := strings.IndexByte(s, 0); i >= 0 { // capabilities after NUL
			s = s[:i]
		}
		sha, ref, ok := strings.Cut(s, " ")
		if !ok || !strings.HasPrefix(ref, "refs/tags/") || strings.HasSuffix(ref, "^{}") {
			continue
		}
		tags = append(tags, remoteTag{Name: strings.TrimPrefix(ref, "refs/tags/"), SHA: sha})
	}
	sort.SliceStable(tags, func(i, j int) bool { return versionLess(tags[i].Name, tags[j].Name) })
	return tags, nil
}

// versionLess compares strings like `sort -V`: digit runs numerically, everything else lexically.
func versionLess(a, b string) bool {
	for a != "" && b != "" {
		ca, cb := a[0], b[0]
		if isDigit(ca) && isDigit(cb) {
			na, ra := splitRun(a, true)
			nb, rb := splitRun(b, true)
			ia, _ := strconv.Atoi(na)
			ib, _ := strconv.Atoi(nb)
			if ia != ib {
				return ia < ib
			}
			a, b = ra, rb
			continue
		}
		sa, ra := splitRun(a, false)
		sb, rb := splitRun(b, false)
		if sa != sb {
			return sa < sb
		}
		a, b = ra, rb
	}
	return len(a) < len(b)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func splitRun(s string, digits bool) (string, string) {
	i := 0
	for i < len(s) && isDigit(s[i]) == digits {
		i++
	}
	return s[:i], s[i:]
}

// downloadTag fetches the tag's source zip and stores its data file. Returns the written path,
// or "" if the archive contains no data file.
func downloadTag(job downloadJob) (string, error) {
	url := fmt.Sprintf("https://github.com/%s/archive/refs/tags/%s.zip", job.repo.GithubRepo, job.tag)
	resp, err := httpClient.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status %s", resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return "", fmt.Errorf("not a zip archive: %w", err)
	}

	// Files live under a single top-level folder: "<repo>-<tag>/data.json".
	candidates := map[string]*zip.File{}
	for _, f := range zr.File {
		parts := strings.Split(f.Name, "/")
		if len(parts) == 2 {
			candidates[parts[1]] = f
		}
	}
	for _, name := range []string{"data.json", "data.txt", "data"} {
		f, ok := candidates[name]
		if !ok {
			continue
		}
		data, err := readZipFile(f)
		if err != nil {
			return "", err
		}
		ext := ".data"
		switch name {
		case "data.json":
			ext = ".json"
			var buf bytes.Buffer
			if err := json.Compact(&buf, data); err != nil {
				return "", fmt.Errorf("minifying json: %w", err)
			}
			data = append(buf.Bytes(), '\n')
		case "data.txt":
			ext = ".txt"
		}
		out := filepath.Join(job.dir, job.cleanTag+ext)
		if err := writeFileAtomic(out, data); err != nil {
			return "", err
		}
		return out, recordSHA(job)
	}
	// Record tags without a data file too, so they aren't fetched again on every run.
	return "", recordSHA(job)
}

// recordSHA marks job's download as complete. It is written last, so an interrupted download is retried.
func recordSHA(job downloadJob) error {
	return writeFileAtomic(shaFile(job.dir, job.cleanTag), []byte(job.sha+"\n"))
}

func readZipFile(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// writeFileAtomic writes via a temp file + rename so an interrupted run never leaves a partial
// file that would be treated as already downloaded.
func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
