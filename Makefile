PREFIX ?= $(HOME)/.local

.PHONY: build test install install-yay-hook uninstall-yay-hook
build:
	go build -o bin/aur-diff-check ./cmd/aur-diff-check
	go build -o bin/aur-diff-review ./cmd/aur-diff-review
	go build -o bin/aur-diff-hook ./cmd/aur-diff-hook

test:
	go test -race ./...

install: build
	install -Dm755 bin/aur-diff-check "$(DESTDIR)$(PREFIX)/bin/aur-diff-check"
	install -Dm755 bin/aur-diff-review "$(DESTDIR)$(PREFIX)/bin/aur-diff-review"
	install -Dm755 bin/aur-diff-hook "$(DESTDIR)$(PREFIX)/bin/aur-diff-hook"
	install -Dm644 hooks/aur_diff_check.lua "$(DESTDIR)$(PREFIX)/share/aur-diff-check/aur_diff_check.lua"

# Activation is explicit and must never modify user config during package staging.
install-yay-hook: build
	@test -z "$(DESTDIR)" || { echo "install-yay-hook cannot be used with DESTDIR" >&2; exit 1; }
	$(MAKE) install
	./bin/aur-diff-hook install --prefix "$(PREFIX)" $(if $(filter 1,$(ADOPT_MANUAL)),--adopt-manual) $(if $(YAY_CONFIG_DIR),--config-dir "$(YAY_CONFIG_DIR)") $(if $(API_KEY_FILE),--api-key-file "$(API_KEY_FILE)")

uninstall-yay-hook: build
	@test -z "$(DESTDIR)" || { echo "uninstall-yay-hook cannot be used with DESTDIR" >&2; exit 1; }
	./bin/aur-diff-hook uninstall --prefix "$(PREFIX)" $(if $(YAY_CONFIG_DIR),--config-dir "$(YAY_CONFIG_DIR)")
