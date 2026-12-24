# Memo for the Hale image. The contract of these targets: core/CONTRACTS.md.
PREFIX  ?= /usr
DESTDIR ?=

# Where Memo comes from. MEMO_SRC is a folder with the patches already applied; without it
# `make build` fetches MEMO_GIT at the version in patches/BASE and applies them.
MEMO_SRC ?=
MEMO_GIT ?= https://github.com/BugraAkdemir/memo.git

GO      ?= go
FLUTTER ?= flutter
export GO FLUTTER

.PHONY: build check install patches clean

build:
	scripts/build.sh "$(MEMO_SRC)" "$(MEMO_GIT)"
	@$(MAKE) --no-print-directory install DESTDIR=build/root PREFIX=/usr

# Starts the packaged Memo against a pretend provider and a pretend system service.
# Needs `make build` first, no root, no network.
check:
	test -z "$$(gofmt -l tests)"
	cd tests && $(GO) vet ./... && $(GO) test -count=1 ./...

install:
	scripts/install.sh "$(DESTDIR)$(PREFIX)"

# Writes the changes in a copy of Memo (branch main, on top of patches/BASE) to patches/.
patches:
	git -C "$(MEMO_SRC)" format-patch -q -N --zero-commit --no-signature -o "$(CURDIR)/patches" "$$(cut -d' ' -f1 patches/BASE)..main"

clean:
	rm -rf build
