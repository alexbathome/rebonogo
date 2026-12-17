// Package sysupdate drives systemd-sysupdate and systemd-sysext.
package sysupdate

import (
	"fmt"
	"os"
	"os/exec"
)

// Options for a systemd-sysupdate run.
type Options struct {
	Component string // empty for the OS itself
	NoVerify  bool   // skip signature checks; development only
}

// Update downloads and installs the newest version, if there is one.
func Update(o Options) error {
	var args []string
	if o.Component != "" {
		args = append(args, "--component="+o.Component)
	}
	if o.NoVerify {
		args = append(args, "--verify=no")
	}
	path, err := exec.LookPath("systemd-sysupdate")
	if err != nil {
		path = "/usr/lib/systemd/systemd-sysupdate" // it has moved between releases
	}
	return run(path, append(args, "update")...)
}

// RefreshExtensions merges the newest installed extensions into /usr.
func RefreshExtensions() error { return run("systemd-sysext", "refresh") }

// RestartActive restarts the units that are running and leaves others alone.
func RestartActive(units ...string) error {
	if err := run("systemctl", "daemon-reload"); err != nil {
		return err
	}
	return run("systemctl", append([]string{"try-restart"}, units...)...)
}

func run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}
