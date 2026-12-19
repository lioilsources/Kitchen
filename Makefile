CONFIG ?= config.dev.yaml
.PHONY: build test run sim bon app-web linux windows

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
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o bin/predavka-server-linux-amd64 ./cmd/server
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o bin/predavka-install-linux-amd64 ./cmd/install
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o bin/predavka-report-linux-amd64 ./tools/report
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o bin/predavka-relay-linux-amd64 ./cmd/relay

# Mini PC s Windows 11; postup docs/install-windows.md
windows:
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o bin/predavka-server-windows-amd64.exe ./cmd/server
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o bin/predavka-install-windows-amd64.exe ./cmd/install
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o bin/predavka-report-windows-amd64.exe ./tools/report
