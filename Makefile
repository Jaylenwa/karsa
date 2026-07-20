.PHONY: build dev dmg dmg-ci clean commit install frontend-install sidecar-install bundle-sidecar bundle-rg sign-macos build-windows build-linux

APP_NAME := Karsa
BUILD_DIR := build/bin
DMG_TEMP := build/dmg_temp
APP_RESOURCES := $(BUILD_DIR)/$(APP_NAME).app/Contents/Resources
NODE_BIN ?= $(shell command -v node)
NODE_ROOT ?= $(shell node -p "const path=require('path'); const bin=path.dirname(process.execPath); process.platform === 'win32' ? bin : path.dirname(bin)" 2>/dev/null)
NPM_FLAGS ?=

install: frontend-install sidecar-install ## Install frontend and sidecar dependencies

frontend-install: ## Install frontend dependencies
	npm install $(NPM_FLAGS) --prefix frontend

sidecar-install: ## Install LLM sidecar dependencies
	npm install $(NPM_FLAGS) --prefix sidecar/llm-runtime

build: install ## Build macOS .app
	wails build
	$(MAKE) bundle-sidecar
	$(MAKE) bundle-rg
	$(MAKE) sign-macos

sign-macos: ## Sign and verify the completed macOS app (ad-hoc unless MACOS_SIGN_IDENTITY is set)
	@./scripts/sign-macos.sh "$(BUILD_DIR)/$(APP_NAME).app"

bundle-sidecar: ## Copy the LLM sidecar and Node runtime into the macOS app bundle
	@mkdir -p $(APP_RESOURCES)/sidecar
	@rm -rf $(APP_RESOURCES)/sidecar/llm-runtime
	@cp -R sidecar/llm-runtime $(APP_RESOURCES)/sidecar/llm-runtime
	@rm -rf $(APP_RESOURCES)/sidecar/llm-runtime/node_modules/.cache
	@test -n "$(NODE_BIN)" || (echo "node not found; install Node.js before building" && exit 1)
	@test -n "$(NODE_ROOT)" || (echo "node root not found; install Node.js before building" && exit 1)
	@test -x "$(NODE_ROOT)/bin/node" || (echo "node runtime root missing bin/node: $(NODE_ROOT)" && exit 1)
	@test -d "$(NODE_ROOT)/lib/node_modules/npm" || (echo "npm runtime not found under $(NODE_ROOT)/lib/node_modules/npm" && exit 1)
	@rm -rf $(APP_RESOURCES)/node
	@mkdir -p $(APP_RESOURCES)/node/bin $(APP_RESOURCES)/node/lib/node_modules
	@cp "$(NODE_ROOT)/bin/node" $(APP_RESOURCES)/node/bin/node
	@cp "$(NODE_ROOT)/bin/npm" $(APP_RESOURCES)/node/bin/npm
	@cp "$(NODE_ROOT)/bin/npx" $(APP_RESOURCES)/node/bin/npx
	@cp -R "$(NODE_ROOT)/lib/node_modules/npm" $(APP_RESOURCES)/node/lib/node_modules/npm
	@chmod +x $(APP_RESOURCES)/node/bin/node
	@[ ! -f $(APP_RESOURCES)/node/bin/npm ] || chmod +x $(APP_RESOURCES)/node/bin/npm
	@[ ! -f $(APP_RESOURCES)/node/bin/npx ] || chmod +x $(APP_RESOURCES)/node/bin/npx

RG_VERSION ?= 15.1.0
bundle-rg: ## Download and bundle ripgrep into the macOS app
	@RG_ARCH=$$(uname -m | sed 's/x86_64/x86_64/;s/arm64/aarch64/') && \
	RG_ARCHIVE="ripgrep-$(RG_VERSION)-$$RG_ARCH-apple-darwin.tar.gz" && \
	RG_TMP="$${TMPDIR:-/tmp}/karsa-rg-$(RG_VERSION)-$$RG_ARCH" && \
	if [ ! -x "$$RG_TMP/rg" ]; then \
		rm -rf "$$RG_TMP" && \
		mkdir -p "$$RG_TMP" && \
		curl --http1.1 -fsSL --retry 3 "https://github.com/BurntSushi/ripgrep/releases/download/$(RG_VERSION)/$$RG_ARCHIVE" | \
			tar -xz -C "$$RG_TMP" --strip-components=1; \
	fi && \
	[ -x "$$RG_TMP/rg" ] || { echo "rg not found after extract"; exit 1; } && \
	mkdir -p $(APP_RESOURCES)/rg/bin && \
	cp "$$RG_TMP/rg" $(APP_RESOURCES)/rg/bin/rg && \
	chmod +x $(APP_RESOURCES)/rg/bin/rg

dmg: build ## Build macOS .dmg (includes .app build)
	@mkdir -p $(DMG_TEMP)
	@cp -r $(BUILD_DIR)/$(APP_NAME).app $(DMG_TEMP)/
	@ln -sf /Applications $(DMG_TEMP)/Applications
	@hdiutil create -volname "$(APP_NAME)" -srcfolder $(DMG_TEMP) -ov -format UDRW $(BUILD_DIR)/$(APP_NAME)_tmp.dmg
	@rm -rf $(DMG_TEMP)
	@mkdir /Volumes/$(APP_NAME) 2>/dev/null || true
	@hdiutil attach $(BUILD_DIR)/$(APP_NAME)_tmp.dmg -mountpoint /Volumes/$(APP_NAME)
	@osascript -e 'tell application "Finder"' \
		-e 'set dmg to disk "$(APP_NAME)"' \
		-e 'open dmg' \
		-e 'set dmgWin to window of dmg' \
		-e 'set current view of dmgWin to icon view' \
		-e 'set toolbar visible of dmgWin to false' \
		-e 'set statusbar visible of dmgWin to false' \
		-e 'set the bounds of dmgWin to {100, 100, 660, 440}' \
		-e 'set theViewOptions to the icon view options of dmgWin' \
		-e 'set arrangement of theViewOptions to not arranged' \
		-e 'set icon size of theViewOptions to 100' \
		-e 'set position of item "$(APP_NAME).app" of dmgWin to {150, 200}' \
		-e 'set position of item "Applications" of dmgWin to {410, 200}' \
		-e 'close dmgWin' \
		-e 'end tell'
	@hdiutil detach /Volumes/$(APP_NAME)
	@hdiutil convert $(BUILD_DIR)/$(APP_NAME)_tmp.dmg -format UDZO -o $(BUILD_DIR)/$(APP_NAME).dmg
	@rm -f $(BUILD_DIR)/$(APP_NAME)_tmp.dmg
	@echo "✅ $(BUILD_DIR)/$(APP_NAME).dmg created"

build-windows: ## Build the Windows installer (must run on Windows)
	@case "$$(uname -s 2>/dev/null)" in \
		Darwin|Linux|*BSD) \
			echo "Windows packages must be built on Windows (WebView2 + go-winres + NSIS)."; \
			echo "On a Windows machine run:  pwsh scripts/build-windows.ps1"; \
			echo "Or push a 'v*' tag / trigger the build-windows GitHub Actions workflow."; \
			exit 1 ;; \
		*) pwsh -File scripts/build-windows.ps1 ;; \
	esac

build-linux: ## Build the Linux AppImage (must run on Linux)
	@case "$$(uname -s 2>/dev/null)" in \
		Linux) bash scripts/build-linux.sh ;; \
		*) \
			echo "Linux packages must be built on Linux (GTK/WebKit + AppImage)."; \
			echo "On a Linux machine run:  bash scripts/build-linux.sh"; \
			echo "Or push a 'v*' tag / trigger the build-linux GitHub Actions workflow."; \
			exit 1 ;; \
	esac

dmg-ci: build ## Build a macOS .dmg without Finder window styling (CI/headless-safe)
	@mkdir -p $(DMG_TEMP)
	@cp -R $(BUILD_DIR)/$(APP_NAME).app $(DMG_TEMP)/
	@ln -sf /Applications $(DMG_TEMP)/Applications
	@hdiutil create -volname "$(APP_NAME)" -srcfolder $(DMG_TEMP) -ov -format UDZO $(BUILD_DIR)/$(APP_NAME).dmg
	@rm -rf $(DMG_TEMP)
	@echo "✅ $(BUILD_DIR)/$(APP_NAME).dmg created"

clean: ## Remove build artifacts
	rm -rf $(BUILD_DIR) $(DMG_TEMP)

dev: install ## Run in development mode
	wails dev

commit: ## Auto commit with current timestamp
	gofmt -s -w .
	git add .
	git commit -m "$$(date '+%Y-%m-%d %H:%M:%S')"
