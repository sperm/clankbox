.PHONY: all portable test install dist test-installer test-security test-security-local
all:
	CGO_ENABLED=0 go build -mod=readonly -tags tea -trimpath -o clankbox .
portable:
	CGO_ENABLED=0 go build -trimpath -o clankbox .
test: portable
	go test ./...
	go vet ./...
	go test -tags tea ./...
	go vet -tags tea ./...
	bash tests/wizard.sh
	bash tests/completion.sh
	bash tests/registry.sh
test-security-local:
	go test -count=1 -v -run '^Test(Security|Mounts|Gateway)' .
test-security: test-security-local
	CGO_ENABLED=0 go test -count=1 -v -tags security -run '^TestPodmanSecurity$$' -timeout 15m .
dist:
	bash packaging/build-installer.sh
test-installer: dist
	bash tests/installer.sh
ifeq ($(strip $(DESTDIR)$(PREFIX)),)
install: dist
	bash dist/install.sh
else
PREFIX ?= /usr/local
install: all
	install -Dm755 clankbox "$(DESTDIR)$(PREFIX)/bin/clankbox"
	for entry in fish:fish/vendor_completions.d/clankbox.fish bash:bash-completion/completions/clankbox zsh:zsh/site-functions/_clankbox; do \
		target="$(DESTDIR)$(PREFIX)/share/$${entry#*:}"; \
		install -Dm644 /dev/null "$$target" && ./clankbox completion "$${entry%%:*}" > "$$target" || exit 1; \
	done
endif
