// Command rebonogo updates a rebonogo node and kexecs into new versions.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/alexbathome/rebonogo/internal/bootentry"
	"github.com/alexbathome/rebonogo/internal/health"
	"github.com/alexbathome/rebonogo/internal/kexec"
	"github.com/alexbathome/rebonogo/internal/sysupdate"
	"github.com/alexbathome/rebonogo/internal/uki"
)

// kexecRequired exists while a newer version is staged, so that tools such as
// kured can drain the node and then run `rebonogo apply`.
const kexecRequired = "/run/rebonogo/kexec-required"

const usage = `usage: rebonogo <command> [flags]

  status               show installed versions
  stage                download the newest OS version to the idle slot
  apply [version]      kexec into the staged version
  rollback             mark the running version bad and kexec into the previous one
  health               check a version on trial; keep it or go back (run at boot)
  extension <name>     update a system extension, such as kubernetes, without kexec
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "rebonogo:", err)
		os.Exit(1)
	}
}

func run(cmd string, args []string) error {
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	noVerify := os.Getenv("REBONOGO_INSECURE_NO_VERIFY") == "1"
	timeout := 5 * time.Minute
	switch cmd {
	case "stage", "extension":
		fs.BoolVar(&noVerify, "insecure-no-verify", noVerify, "skip update signature checks (development only)")
	case "health":
		fs.DurationVar(&timeout, "timeout", timeout, "how long the node may take to become healthy")
	case "status", "apply", "rollback":
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	default:
		return fmt.Errorf("unknown command %q\n%s", cmd, usage)
	}
	if err := fs.Parse(args); err != nil {
		return err
	}

	if cmd == "extension" {
		if fs.NArg() != 1 {
			return errors.New("extension needs a name")
		}
		return extension(fs.Arg(0), noVerify)
	}

	running, err := runningVersion()
	if err != nil {
		return err
	}
	switch cmd {
	case "status":
		return status(running)
	case "stage":
		return stage(running, noVerify)
	case "apply":
		return apply(running, fs.Arg(0))
	case "rollback":
		return rollback(running)
	default:
		return checkHealth(running, timeout)
	}
}

func status(running string) error {
	es, err := entries()
	if err != nil {
		return err
	}
	for _, e := range es {
		mark := " "
		if e.Version == running {
			mark = "*"
		}
		fmt.Printf("%s %s\t%s\n", mark, e.Version, e.Status())
	}
	if e, ok := es.Update(running); ok {
		fmt.Printf("version %s is staged; run `rebonogo apply` to switch to it\n", e.Version)
	}
	return nil
}

func stage(running string, noVerify bool) error {
	if err := sysupdate.Update(sysupdate.Options{NoVerify: noVerify}); err != nil {
		return err
	}
	es, err := entries()
	if err != nil {
		return err
	}
	e, ok := es.Update(running)
	if !ok {
		fmt.Printf("version %s is up to date\n", running)
		if err := os.Remove(kexecRequired); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	fmt.Printf("version %s is staged\n", e.Version)
	if err := os.MkdirAll(filepath.Dir(kexecRequired), 0o755); err != nil {
		return err
	}
	return os.WriteFile(kexecRequired, []byte(e.Version+"\n"), 0o644)
}

// apply switches to version, or to the newest staged one. Naming a version
// allows retrying one that failed.
func apply(running, version string) error {
	es, err := entries()
	if err != nil {
		return err
	}
	target, ok := es.Update(running)
	if version != "" {
		target, ok = es.Find(version)
	}
	if !ok {
		return errors.New("no version to switch to; run `rebonogo stage` first")
	}
	return switchTo(target)
}

func rollback(running string) error {
	es, err := entries()
	if err != nil {
		return err
	}
	target, ok := es.Fallback(running)
	if !ok {
		return errors.New("no previous good version to go back to")
	}
	// Otherwise the next power cycle would start the newer, unwanted version.
	if cur, ok := es.Find(running); ok && !cur.Bad() {
		if _, err := cur.MarkTrying(); err != nil {
			return err
		}
	}
	return switchTo(target)
}

// checkHealth settles whether a version on trial stays. Versions already known
// to be good are never rolled back automatically.
func checkHealth(running string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	healthErr := health.New().Wait(ctx)

	es, err := entries()
	if err != nil {
		return errors.Join(healthErr, err)
	}
	cur, ok := es.Find(running)
	if !ok || !cur.Counted {
		return healthErr
	}
	if healthErr == nil {
		if _, err := cur.MarkGood(); err != nil {
			return err
		}
		fmt.Printf("version %s is healthy, keeping it\n", running)
		return nil
	}
	fmt.Fprintf(os.Stderr, "version %s is unhealthy, going back: %v\n", running, healthErr)
	return rollback(running)
}

// switchTo kexecs into e. Unless e is known good it is on trial afterwards.
func switchTo(e bootentry.Entry) error {
	img, err := uki.Open(e.Path())
	if err != nil {
		return err
	}
	if v := img.Version(); v != e.Version {
		return fmt.Errorf("%s contains version %q", e.Path(), v)
	}
	if err := kexec.Load(img); err != nil {
		return err
	}
	trying := e
	if e.Counted {
		if trying, err = e.MarkTrying(); err != nil {
			return err
		}
	}
	fmt.Printf("switching to version %s\n", e.Version)
	if err := kexec.Exec(); err != nil {
		return errors.Join(err, trying.Restore(e))
	}
	return nil
}

func extension(name string, noVerify bool) error {
	if err := sysupdate.Update(sysupdate.Options{Component: name, NoVerify: noVerify}); err != nil {
		return err
	}
	if err := sysupdate.RefreshExtensions(); err != nil {
		return err
	}
	units, err := os.ReadFile(filepath.Join("/usr/lib/rebonogo/extensions", name+".units"))
	if os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	return sysupdate.RestartActive(strings.Fields(string(units))...)
}

func entries() (bootentry.Entries, error) {
	out, err := exec.Command("bootctl", "--print-boot-path").Output()
	if err != nil {
		return nil, fmt.Errorf("finding the boot partition: %w", err)
	}
	return bootentry.List(filepath.Join(strings.TrimSpace(string(out)), "EFI/Linux"))
}

func runningVersion() (string, error) {
	b, err := os.ReadFile("/usr/lib/os-release")
	if err != nil {
		return "", err
	}
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "IMAGE_VERSION="); ok {
			return strings.Trim(v, `"'`), nil
		}
	}
	return "", errors.New("/usr/lib/os-release has no IMAGE_VERSION")
}
