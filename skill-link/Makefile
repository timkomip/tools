BINARY := skill-link
BIN_DIR := bin

# Where `make install` puts the binary. Override with the environment:
#   SKILL_LINK_INSTALL_DIR=/usr/local/bin make install
SKILL_LINK_INSTALL_DIR ?= $(HOME)/bin

GO ?= go
GOFLAGS ?=
LDFLAGS := -s -w

.DEFAULT_GOAL := build

.PHONY: build
build: $(BIN_DIR)/$(BINARY)

$(BIN_DIR)/$(BINARY): $(wildcard *.go) go.mod go.sum
	@mkdir -p $(BIN_DIR)
	$(GO) build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o $@ .

.PHONY: install
install: build
	@mkdir -p $(SKILL_LINK_INSTALL_DIR)
	install -m 0755 $(BIN_DIR)/$(BINARY) $(SKILL_LINK_INSTALL_DIR)/$(BINARY)
	@echo "installed $(SKILL_LINK_INSTALL_DIR)/$(BINARY)"

.PHONY: uninstall
uninstall:
	rm -f $(SKILL_LINK_INSTALL_DIR)/$(BINARY)

.PHONY: test
test:
	$(GO) test ./...

.PHONY: cover
cover:
	$(GO) test -coverprofile=coverage.out ./...
	$(GO) tool cover -func=coverage.out | tail -1

.PHONY: fmt
fmt:
	$(GO) fmt ./...

.PHONY: vet
vet:
	$(GO) vet ./...

.PHONY: check
check: fmt vet test

.PHONY: clean
clean:
	rm -rf $(BIN_DIR) coverage.out
