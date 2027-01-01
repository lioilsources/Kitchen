CONFIG ?= config.dev.yaml
.PHONY: build test run sim bon app-web linux windows windows-zip

# Soubory, které se rozdávají (linux, windows), se staví s -trimpath: v binárce nezůstanou cesty z vývojového
# počítače. VERSION=windows-test-2 pojmenuje vydání; jméno je pak v logu serveru a na prvním řádku instalátoru.
VERSION ?=
DIST = CGO_ENABLED=0 go build -trimpath -ldflags "-X github.com/lioilsources/Kitchen/internal/buildinfo.Version=$(VERSION)"
WINDOWS_ZIP = predavka-$(or $(VERSION),windows).zip
# $(call no-local-paths,soubory): zastaví make, když v souborech zůstala domovská složka nebo cesta k repu.
no-local-paths = @! LC_ALL=C grep -a -l -F -e "$(HOME)" -e "$(CURDIR)" $(1) \
	|| { echo "V souborech zůstala cesta z tohoto počítače."; exit 1; }

build:
	go build -o bin/predavka-server ./cmd/server
	go build -o bin/sim ./tools/sim
	go build -o bin/escpos-send ./tools/escpos-send
	go build -o bin/escpos-capture ./tools/escpos-capture
	go build -o bin/escpos-parse ./tools/escpos-parse
	go build -o bin/report ./tools/report
	go build -o bin/predavka-relay ./cmd/relay

test:
	go vet ./...
	go test ./...
	cd apps/display && flutter analyze && flutter test

run: build
	./bin/predavka-server -config $(CONFIG)

sim:
	go run ./tools/sim -url http://localhost:8088 -rate 40 -cooks -speed 10

bon:
	go run ./tools/escpos-send -addr localhost:9100 -table 7

# Flutter web build servírovaný serverem na /app/ (config: app_dir: apps/display/build/web)
app-web:
	cd apps/display && flutter build web --release --base-href /app/

# N100 box (Linux amd64); čistý Go SQLite → bez CGO
linux:
	GOOS=linux GOARCH=amd64 $(DIST) -o bin/predavka-server-linux-amd64 ./cmd/server
	GOOS=linux GOARCH=amd64 $(DIST) -o bin/predavka-install-linux-amd64 ./cmd/install
	GOOS=linux GOARCH=amd64 $(DIST) -o bin/predavka-report-linux-amd64 ./tools/report
	GOOS=linux GOARCH=amd64 $(DIST) -o bin/predavka-relay-linux-amd64 ./cmd/relay
	$(call no-local-paths,bin/predavka-*-linux-amd64)

# Počítač s Windows 11; postup docs/install-windows.md
windows:
	GOOS=windows GOARCH=amd64 $(DIST) -o bin/predavka-server-windows-amd64.exe ./cmd/server
	GOOS=windows GOARCH=amd64 $(DIST) -o bin/predavka-install-windows-amd64.exe ./cmd/install
	GOOS=windows GOARCH=amd64 $(DIST) -o bin/predavka-report-windows-amd64.exe ./tools/report
	$(call no-local-paths,bin/predavka-*-windows-amd64.exe)

# Balík ke stažení: tři programy a návod ke zkoušce (docs/windows-test.md jako NAVOD.md).
# VERSION=windows-test-2 make windows-zip → bin/predavka-windows-test-2.zip
windows-zip: windows
	rm -f bin/$(WINDOWS_ZIP)
	cp docs/windows-test.md bin/NAVOD.md
	cd bin && zip -q -X $(WINDOWS_ZIP) predavka-install-windows-amd64.exe predavka-report-windows-amd64.exe \
		predavka-server-windows-amd64.exe NAVOD.md
	@echo bin/$(WINDOWS_ZIP)
