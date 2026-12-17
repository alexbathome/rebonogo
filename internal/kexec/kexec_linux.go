// Package kexec loads a UKI for kexec and switches to it.
package kexec

import (
	"fmt"
	"os"
	"os/exec"

	"golang.org/x/sys/unix"

	"github.com/alexbathome/rebonogo/internal/uki"
)

// Load stages img as the kernel that the next kexec starts.
func Load(img *uki.Image) error {
	kernel, err := memfd("kernel", img.Kernel)
	if err != nil {
		return err
	}
	defer kernel.Close()

	flags, initrdFd := unix.KEXEC_FILE_NO_INITRAMFS, -1
	if len(img.Initrd) > 0 {
		initrd, err := memfd("initrd", img.Initrd)
		if err != nil {
			return err
		}
		defer initrd.Close()
		flags, initrdFd = 0, int(initrd.Fd())
	}
	if err := unix.KexecFileLoad(int(kernel.Fd()), initrdFd, img.Cmdline, flags); err != nil {
		return fmt.Errorf("kexec_file_load: %w", err)
	}
	return nil
}

// Exec shuts services down cleanly and jumps into the loaded kernel. systemctl
// leaves an already loaded kernel alone. It returns before the switch happens.
func Exec() error {
	cmd := exec.Command("systemctl", "kexec")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func memfd(name string, data []byte) (*os.File, error) {
	fd, err := unix.MemfdCreate("rebonogo-"+name, unix.MFD_CLOEXEC)
	if err != nil {
		return nil, fmt.Errorf("memfd_create: %w", err)
	}
	f := os.NewFile(uintptr(fd), name)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return nil, fmt.Errorf("writing %s memfd: %w", name, err)
	}
	return f, nil
}
