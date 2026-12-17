# rebonogo build. Images are built by mkosi on Linux; on macOS that happens in a
# Lima VM, which `make builder` creates. `make help` lists the targets.
# All build results go to out/.

VERSION ?= 1
ARCH ?= $(subst aarch64,arm64,$(subst x86_64,x86-64,$(shell uname -m)))
# Where nodes look for updates, below which are os/ and kubernetes/.
UPDATE_URL ?= http://10.0.2.2:8080
PROFILES ?= dev
KUBERNETES ?= 1.37.4
BUILDER ?= rebonogo-build
# Name of the VM for run and ssh; its disk is kept in out/vm/$(VM).
VM ?= dev

ifeq ($(shell uname),Darwin)
RUN = limactl shell $(BUILDER)
endif

.PHONY: help
help: ## Show this help
	@awk -F ':.*## ' '/^[a-z0-9-]+:.*## / { printf "  %-12s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

.PHONY: builder
builder: ## Create or start the Fedora builder VM (macOS only)
	if limactl list -q | grep -qx $(BUILDER); then \
		limactl start $(BUILDER); \
	else \
		limactl start --tty=false --name=$(BUILDER) --set '.param.repo="$(CURDIR)"' --timeout 20m hack/lima.yaml; \
	fi

.PHONY: test
test: ## Vet and unit test the agent, and build it for both architectures
	test -z "$$(gofmt -l cmd internal)"
	go vet ./...
	GOOS=linux go vet ./...
	go test ./...
	hack/build-agent.sh arm64
	hack/build-agent.sh x86-64

.PHONY: agent
agent: ## Build the agent for ARCH
	hack/build-agent.sh $(ARCH)

.PHONY: image
image: agent ## Build OS version VERSION
	$(RUN) hack/build-image.sh $(VERSION) $(ARCH) $(UPDATE_URL) $(PROFILES)

.PHONY: sysext
sysext: ## Build the Kubernetes extension for version KUBERNETES
	$(RUN) sysext/kubernetes/build.sh $(KUBERNETES) $(ARCH)

.PHONY: run
run: ## Boot VERSION in QEMU; the disk is kept in out/vm/$VM
	ARCH=$(ARCH) VM=$(VM) hack/qemu.sh $(VERSION)

.PHONY: ssh
ssh: ## Connect to the VM started by `make run`
	ssh -F out/vm/$(VM)/ssh_config node

.PHONY: serve
serve: ## Offer everything in out/ to the VM started by `make run`
	hack/serve.sh

.PHONY: e2e-images
e2e-images: ## Build what the end-to-end tests need
	$(MAKE) image VERSION=1
	$(MAKE) image VERSION=2
	$(MAKE) image VERSION=3
	$(MAKE) image VERSION=4 PROFILES="dev test-broken"
	$(MAKE) image VERSION=5 PROFILES="dev test-panic"
	$(MAKE) sysext KUBERNETES=1.37.3
	$(MAKE) sysext KUBERNETES=1.37.4

.PHONY: e2e
e2e: ## Run the end-to-end tests in QEMU
	test/e2e/run.sh
