# bWallpaper

A lightweight native desktop app for daily wallpapers, built with Go and [NSGo](https://github.com/nsgo-dev/nsgo).

## Features

- **Daily Wallpapers**: Browse and preview up to 8 recent daily wallpapers with one-click desktop application.
- **UHD / FHD Resolution**: Supports `3840x2160` (UHD) with automatic fallback to `1920x1080` (FHD).
- **Regional Markets**: Switch between multiple regional markets (`zh-TW`, `en-US`, `ja-JP`, `zh-CN`, `en-GB`, `de-DE`).
- **System Tray & Auto Update**: Runs quietly in the system tray, checks periodically for daily updates, and supports launching at login.
- **Local Cache Management**: Caches downloaded images locally with one-click cache clearing.

## Install (Windows)

Using [Scoop](https://scoop.sh):

```sh
scoop install https://github.com/znbang/bwallpaper/releases/latest/download/bwallpaper.json
```

Or download the zip archive from [GitHub Releases](https://github.com/znbang/bwallpaper/releases/latest).

## Requirements

- Go `1.27+`
- Windows x64 (primary build target)

## Usage

```sh
# Run in development mode with hot reload
make dev

# Build portable Windows x64 executable
make build

# Build Windows x64 release with installer
make release

# Run unit and UI tests
make test

# Static checks
make vet
make check
```
