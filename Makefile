# Memo for the Hale image. The contract of these targets: core/CONTRACTS.md.
PREFIX  ?= /usr
DESTDIR ?=

# Where Memo comes from. MEMO_SRC is a folder with the patches already applied; without it
# `make build` fetches MEMO_GIT at the version in patches/BASE and applies them.
MEMO_SRC ?=
MEMO_GIT ?= https://github.com/BugraAkdemir/memo.git

# Where newer versions are published: the address of the manifest, {arch} for amd64 or arm64.
# Empty: the installed updater says that it knows no address.
MEMO_UPDATES ?=
# The oldest Hale that a release works with.
HALE ?= 45

GO      ?= go
FLUTTER ?= flutter
export GO FLUTTER MEMO_UPDATES

.PHONY: build check install install-medium release patches newer-memo clean

build:
	scripts/build.sh "$(MEMO_SRC)" "$(MEMO_GIT)"
	@$(MAKE) --no-print-directory install DESTDIR=build/root PREFIX=/usr

# Starts the packaged Memo against a pretend provider and a pretend system service.
# Needs `make build` first, no root, no network.
check:
	test -z "$$(gofmt -l tests updater)"
	cd updater && $(GO) vet ./... && $(GO) test -count=1 ./...
	cd tests && $(GO) vet ./... && $(GO) test -count=1 ./...

install:
	scripts/install.sh "$(DESTDIR)$(PREFIX)"

install-medium:
	scripts/install-medium.sh "$(DESTDIR)$(PREFIX)"

# Archive, manifest and signature of what `make build` built, in the folder OUT. Uploads nothing.
release:
	cd updater && $(GO) run ./cmd/memo-release -memo "$(CURDIR)/build/root/usr/lib/memo" -key "$(abspath $(KEY))" \
	  -url "$(URL)" -out "$(abspath $(OUT))" -arch "$$($(GO) env GOARCH)" -hale $(HALE)

# Writes the changes in a copy of Memo (branch main, on top of patches/BASE) to patches/. The
# README says how to make such a copy.
patches:
	scripts/patches.sh "$(MEMO_SRC)"

# Moves the copy of Memo and patches/ to the newest tag of MEMO_GIT.
newer-memo:
	scripts/newer-memo.sh "$(MEMO_SRC)" "$(MEMO_GIT)"
	@$(MAKE) --no-print-directory patches

clean:
	rm -rf build
