.DEFAULT_GOAL := build
.PHONY: build release dev test vet check clean

build:
	go tool nsgo build -target windows_x64 -installers=false

release:
	go tool nsgo build -target windows_x64

dev:
	go tool nsgo dev

test:
	go test -v ./...

vet:
	go vet ./...

check:
	go tool nsgo check

clean:
	go clean ./...
	powershell -NoProfile -Command "if (Test-Path dist) { Remove-Item -Recurse -Force dist }"
