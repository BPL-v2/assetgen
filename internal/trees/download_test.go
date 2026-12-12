package trees

import (
	"sort"
	"testing"
)

func TestCleanTagName(t *testing.T) {
	for _, c := range []struct {
		tag     string
		allTags bool
		want    string
		ok      bool
	}{
		{"3.25.0-atlas", false, "3.25", true},
		{"3.25.0", false, "3.25", true},
		{"3.25.1", false, "", false},
		{"0.3.1", true, "0.3.1", true},
	} {
		got, ok := cleanTagName(c.tag, c.allTags)
		if got != c.want || ok != c.ok {
			t.Errorf("cleanTagName(%q, %v) = %q, %v; want %q, %v", c.tag, c.allTags, got, ok, c.want, c.ok)
		}
	}
}

func TestVersionLess(t *testing.T) {
	tags := []string{"3.10.0", "3.9.0", "3.25.0-atlas", "3.2.0", "3.25.0"}
	sort.SliceStable(tags, func(i, j int) bool { return versionLess(tags[i], tags[j]) })
	want := []string{"3.2.0", "3.9.0", "3.10.0", "3.25.0", "3.25.0-atlas"}
	for i := range want {
		if tags[i] != want[i] {
			t.Fatalf("sorted = %v, want %v", tags, want)
		}
	}
}

func TestAlreadyDownloadedTracksRef(t *testing.T) {
	dir := t.TempDir()
	if alreadyDownloaded(dir, "3.27", "aaa") {
		t.Fatal("empty cache reported as downloaded")
	}
	if err := recordSHA(downloadJob{dir: dir, cleanTag: "3.27", sha: "aaa"}); err != nil {
		t.Fatal(err)
	}
	if !alreadyDownloaded(dir, "3.27", "aaa") {
		t.Fatal("recorded ref not recognised")
	}
	if alreadyDownloaded(dir, "3.27", "bbb") {
		t.Fatal("moved tag should be downloaded again")
	}
}
