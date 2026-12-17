# rebonogo

rebo(ot) no go. Immutable Linux with no reboots, meant to become a Kubernetes
node OS.

## Concepts

- **A/B `/usr` partitions.** One is filled with the update while the other runs.
- **kexec instead of reboot.** Switching versions starts the new kernel directly,
  without going through firmware. If the new version is unhealthy, the node
  kexecs back.
- **Kubernetes is a system extension.** It updates on its own, by restarting
  kubelet and containerd while containers keep running.

The base is Fedora 45, built with [mkosi](https://mkosi.systemd.io). Updates are
downloaded by `systemd-sysupdate`; a small Go agent, `rebonogo`, does the rest.
[docs/architecture.md](docs/architecture.md) explains how and why, and lists what
is **not** ready for production.

## Try it

On macOS you need Go, `qemu` and `lima` from Homebrew, and `zstd`. On Linux you
need Go, QEMU and the packages listed in `hack/lima.yaml`.

```sh
make builder            # macOS only: Fedora VM that runs mkosi
make image VERSION=1
make image VERSION=2
make run VERSION=1      # boots in this terminal; Ctrl-a x quits
```

In two more terminals:

```sh
make serve
```

```sh
make ssh
rebonogo status
rebonogo stage --insecure-no-verify   # development updates are unsigned
rebonogo apply                        # kexec into version 2
```

For a one-node cluster, build the extension with `make sysext` before
`make serve`, then run `rebonogo extension --insecure-no-verify kubernetes` on
the node and follow `test/e2e/kubernetes.sh`, which uses the files in
`example/single-node`.

## Test

```sh
make test               # unit tests
make e2e-images e2e     # update, rollback, panic and Kubernetes, in QEMU
```

## Layout

| Path | Contents |
|---|---|
| `cmd/`, `internal/` | the agent |
| `image/` | the OS image, its partitions and update definitions |
| `sysext/kubernetes/` | the Kubernetes extension, with pinned versions and checksums |
| `hack/` | build, run and serve scripts |
| `test/e2e/` | end-to-end tests |
| `example/` | configuration for a one-node cluster |
