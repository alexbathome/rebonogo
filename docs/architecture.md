# Architecture

## Disk

| Partition | Size | Contents |
|---|---|---|
| ESP | 1 GiB | sd-boot and one unified kernel image (UKI) per installed version |
| usr A, verity A | 2 GiB, 64 MiB | a version of `/usr`: erofs, protected by dm-verity |
| usr B, verity B | 2 GiB, 64 MiB | the other version; empty after installation |
| root | the rest | `/etc` and `/var`; survives updates |

The image contains only the ESP and slot A. `systemd-repart` adds the rest on
first boot. Each UKI carries the `usrhash=` of its own `/usr`, so a kernel cannot
start with the wrong one.

`/etc` starts out empty. `tmpfiles.d/etc.conf` links files in it to the copies in
`/usr/share/factory/etc`, so updates carry configuration along.

## OS updates

1. `rebonogo stage` (on a timer) runs `systemd-sysupdate`, which writes the free
   slot and, last, the UKI. `/run/rebonogo/kexec-required` then exists. Nothing
   switches by itself: an administrator or a tool such as
   [kured](https://kured.dev) drains the node and runs `rebonogo apply`.
2. `rebonogo apply` loads the kernel, marks the UKI as on trial, and runs
   `systemctl kexec`, which stops services cleanly first.
3. `rebonogo health` runs on every boot. A version on trial is kept if the system
   reaches `running` with no failed units, and, in a cluster, kubelet is healthy.
   Otherwise the node goes back.

All state is in the UKI's file name, in the format sd-boot uses for
[boot counting](https://systemd.io/AUTOMATIC_BOOT_ASSESSMENT):

| Name | Meaning |
|---|---|
| `rebonogo_2_arm64+3-0.efi` | staged |
| `rebonogo_2_arm64+0-1.efi` | on trial, or failed |
| `rebonogo_2_arm64.efi` | good |

A trial version looks used up to sd-boot from the start. Whatever goes wrong:

| Failure | Result | Firmware reset |
|---|---|---|
| a unit fails, or boot takes over 5 minutes | the agent kexecs back | no |
| kernel panic | reset after 10 s, sd-boot starts the old version | yes |
| power loss during the trial | sd-boot starts the old version | yes |

A failed version is not applied again unless named: `rebonogo apply 2`.

A hang so early that the agent never starts is not covered; that needs a hardware
watchdog (`RuntimeWatchdogSec=`, `KExecWatchdogSec=`).

### Why the agent loads the kernel

Fedora's arm64 kernel is compressed (`EFI_ZBOOT`) and sits inside the UKI. The
kernel's `kexec_file_load` accepts neither wrapper on arm64. systemd 262 removes
the outer one but not the inner one. `internal/uki` removes both. Once systemd
can do this, the package can go, except that rollback also needs to choose a
specific UKI.

`systemd-bless-boot` is masked because it relies on EFI variables that sd-boot
sets, and these still describe the last firmware boot after a kexec. For the same
reason, the firmware times in `systemd-analyze` are meaningless after a kexec.

## Kubernetes updates

`rebonogo extension kubernetes` downloads a new extension image to
`/var/lib/extensions/kubernetes.raw.v/`, where `systemd-sysext` picks the newest.
Then it restarts containerd and kubelet if they were running. Containers are not
affected, as their shims outlive containerd.

The extension contains upstream static binaries, and matches the OS by
`ID=rebonogo` and `SYSEXT_LEVEL=1` instead of the Fedora release. Raise the level
in both places if an OS change breaks existing extensions.

This is never automatic: minor Kubernetes upgrades need `kubeadm upgrade`, and
version skew rules apply.

Paths that usually are below `/usr` need care, as it is read-only. CNI plugins
from add-ons go to `/opt/cni/bin`; kubelet's volume plugins are moved to
`/var/lib/kubelet/volumeplugins` in `example/single-node/kubeadm.yaml`.

## Not ready for production

- **Secure Boot.** Unpacking the arm64 kernel drops its signature. With Secure
  Boot on, the kernel is expected to refuse it. Untested.
- **TPM measurements.** kexec skips the UKI's boot stub, so PCRs describe the
  version that the firmware started, not the one running.
- **Update signing.** Nodes refuse unsigned updates, but there is no release key,
  signing step or update server yet. The public key belongs in
  `/usr/lib/systemd/import-pubring.pgp`.
- **SELinux** is off. Enabling it needs labels in the image and the extension.
- **Draining.** The agent does not talk to the cluster.
- **Access.** Only the `dev` profile has SSH. Images without it need some way to
  join a cluster, for instance systemd credentials.
- **x86-64** is prepared but has never been built as an image or booted.

## Testing on a Mac

QEMU with macOS acceleration cannot restart a CPU that was stopped, and kexec
stops all but one. Taking a CPU offline and online again crashes such a VM even
without kexec. With emulation (`-accel tcg`) all CPUs return. `hack/qemu.sh`
therefore uses one CPU on a Mac, and behaviour with several CPUs should be tested
on real hardware or KVM.

`test/e2e` runs QEMU with `-no-reboot` where no firmware reset may happen, and
counts firmware starts on the serial console.
