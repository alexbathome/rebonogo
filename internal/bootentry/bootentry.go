// Package bootentry manages the UKIs on the EFI system partition.
//
// File names carry all update state, using the boot counting scheme sd-boot
// understands (https://systemd.io/AUTOMATIC_BOOT_ASSESSMENT):
//
//	rebonogo_2_arm64+3-0.efi  staged, never tried
//	rebonogo_2_arm64+0-1.efi  on trial, or failed; sd-boot avoids it
//	rebonogo_2_arm64.efi      known good
package bootentry

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const prefix = "rebonogo_"

var nameRE = regexp.MustCompile(`^` + prefix + `([^_+]+)_([^_+]+?)(?:\+(\d+)(?:-(\d+))?)?\.efi$`)

// Entry is one UKI.
type Entry struct {
	Dir, Version, Arch string
	Counted            bool // has a try counter, so is not known good
	Left, Done         int

	// name is the file name as found. The same state has several spellings
	// (+3 and +3-0), so it cannot be rebuilt from the other fields.
	name string
}

// Parse interprets a UKI file name.
func Parse(dir, name string) (Entry, bool) {
	m := nameRE.FindStringSubmatch(name)
	if m == nil {
		return Entry{}, false
	}
	e := Entry{Dir: dir, Version: m[1], Arch: m[2], Counted: m[3] != "", name: name}
	var err error
	if e.Counted {
		if e.Left, err = strconv.Atoi(m[3]); err != nil {
			return Entry{}, false
		}
	}
	if m[4] != "" {
		if e.Done, err = strconv.Atoi(m[4]); err != nil {
			return Entry{}, false
		}
	}
	return e, true
}

// Path is the entry's current file.
func (e Entry) Path() string { return filepath.Join(e.Dir, e.name) }

// Bad reports whether the entry used up its tries.
func (e Entry) Bad() bool { return e.Counted && e.Left == 0 }

// Status is a short human readable description.
func (e Entry) Status() string {
	switch {
	case !e.Counted:
		return "good"
	case e.Left == 0:
		return "unproven or failed"
	default:
		return "staged"
	}
}

// MarkGood removes the try counter.
func (e Entry) MarkGood() (Entry, error) {
	n := e
	n.Counted, n.Left, n.Done = false, 0, 0
	n.name = prefix + e.Version + "_" + e.Arch + ".efi"
	return e.rename(n)
}

// MarkTrying makes sd-boot avoid the entry until MarkGood is called, so that
// any reset during its first boot lands on the previous version.
func (e Entry) MarkTrying() (Entry, error) {
	n := e
	n.Counted, n.Left, n.Done = true, 0, e.Done+1
	n.name = fmt.Sprintf("%s%s_%s+0-%d.efi", prefix, e.Version, e.Arch, n.Done)
	return e.rename(n)
}

// Restore renames the entry back to an earlier state.
func (e Entry) Restore(old Entry) error {
	_, err := e.rename(old)
	return err
}

func (e Entry) rename(n Entry) (Entry, error) {
	if n == e {
		return e, nil
	}
	if err := os.Rename(e.Path(), n.Path()); err != nil {
		return e, err
	}
	return n, syncDir(e.Dir)
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// Entries is sorted newest first.
type Entries []Entry

// List reads all rebonogo UKIs in dir.
func List(dir string) (Entries, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var es Entries
	for _, f := range files {
		if e, ok := Parse(dir, f.Name()); ok {
			es = append(es, e)
		}
	}
	slices.SortFunc(es, func(a, b Entry) int { return CompareVersions(b.Version, a.Version) })
	return es, nil
}

// Find returns the entry for version.
func (es Entries) Find(version string) (Entry, bool) {
	for _, e := range es {
		if e.Version == version {
			return e, true
		}
	}
	return Entry{}, false
}

// Update is the newest version above running that has not failed.
func (es Entries) Update(running string) (Entry, bool) {
	for _, e := range es {
		if CompareVersions(e.Version, running) > 0 && !e.Bad() {
			return e, true
		}
	}
	return Entry{}, false
}

// Fallback is the newest known good version other than running.
func (es Entries) Fallback(running string) (Entry, bool) {
	for _, e := range es {
		if e.Version != running && !e.Counted {
			return e, true
		}
	}
	return Entry{}, false
}

var partRE = regexp.MustCompile(`\d+|[a-zA-Z]+`)

// CompareVersions orders versions made of numbers and words, such as 1.10 and
// 20261217.2. Numbers compare by value and sort after words.
func CompareVersions(a, b string) int {
	as, bs := partRE.FindAllString(a, -1), partRE.FindAllString(b, -1)
	for i := 0; i < len(as) && i < len(bs); i++ {
		x, y := as[i], bs[i]
		xn, yn := x[0] <= '9', y[0] <= '9'
		switch {
		case xn && yn:
			x, y = strings.TrimLeft(x, "0"), strings.TrimLeft(y, "0")
			if len(x) != len(y) {
				return len(x) - len(y)
			}
		case xn:
			return 1
		case yn:
			return -1
		}
		if c := strings.Compare(x, y); c != 0 {
			return c
		}
	}
	return len(as) - len(bs)
}
