package bootentry

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func list(t *testing.T, dir string) Entries {
	t.Helper()
	es, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	return es
}

func TestParseRoundTrip(t *testing.T) {
	for _, n := range []string{"rebonogo_1_arm64.efi", "rebonogo_2.1_x86-64+3.efi", "rebonogo_2_arm64+3-0.efi", "rebonogo_3_arm64+0-1.efi"} {
		e, ok := Parse("/d", n)
		if !ok || e.Path() != "/d/"+n {
			t.Errorf("%s: ok=%v path=%s", n, ok, e.Path())
		}
	}
	for _, n := range []string{"other_1_arm64.efi", "rebonogo_1.efi", "rebonogo_1_arm64.efi.tmp", "rebonogo_1_arm64+x.efi"} {
		if _, ok := Parse("/d", n); ok {
			t.Errorf("%s: should not parse", n)
		}
	}
}

// A trial must look bad to sd-boot until it is proven, and a failed one must
// not be picked again.
func TestTrial(t *testing.T) {
	dir := write(t, "rebonogo_1_arm64.efi", "rebonogo_2_arm64+3-0.efi", "ignored.efi")
	staged, ok := list(t, dir).Update("1")
	if !ok || staged.Version != "2" {
		t.Fatalf("update = %+v, %v", staged, ok)
	}
	trying, err := staged.MarkTrying()
	if err != nil {
		t.Fatal(err)
	}
	if got := filepath.Base(trying.Path()); got != "rebonogo_2_arm64+0-1.efi" {
		t.Errorf("trying = %s", got)
	}
	es := list(t, dir)
	if e, ok := es.Update("1"); ok {
		t.Errorf("failed version offered again: %+v", e)
	}
	if e, ok := es.Fallback("2"); !ok || e.Version != "1" {
		t.Errorf("fallback = %+v, %v", e, ok)
	}
	if _, ok := es.Fallback("1"); ok {
		t.Error("unproven version offered as a fallback")
	}
	if _, err := trying.MarkGood(); err != nil {
		t.Fatal(err)
	}
	if e, ok := list(t, dir).Find("2"); !ok || e.Counted {
		t.Errorf("after MarkGood: %+v, %v", e, ok)
	}
}

func TestRestore(t *testing.T) {
	dir := write(t, "rebonogo_2_arm64+3.efi")
	old := list(t, dir)[0]
	trying, err := old.MarkTrying()
	if err != nil {
		t.Fatal(err)
	}
	if err := trying.Restore(old); err != nil {
		t.Fatal(err)
	}
	if got := list(t, dir)[0]; got != old {
		t.Errorf("got %+v, want %+v", got, old)
	}
}

func TestCompareVersions(t *testing.T) {
	ordered := []string{"1", "1.2", "1.10", "2", "9", "10", "20261217", "20261217.1", "20261218"}
	for i, a := range ordered {
		for j, b := range ordered {
			got := CompareVersions(a, b)
			if (got < 0) != (i < j) || (got > 0) != (i > j) {
				t.Errorf("CompareVersions(%s, %s) = %d", a, b, got)
			}
		}
	}
	if CompareVersions("007", "7") != 0 {
		t.Error("leading zeros should not matter")
	}
}
