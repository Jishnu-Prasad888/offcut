BIN ?= $(HOME)/.local/bin
APPS ?= $(HOME)/.local/share/applications
ICONS ?= $(HOME)/.local/share/icons/hicolor/scalable/apps

all: ui build

ui:
	cd frontend && npm install && npm run build

build:
	go build -trimpath -ldflags "-s -w" -o offcut .

# No window or GTK needed: command line, rendering and browser view only.
headless:
	CGO_ENABLED=0 go build -tags nogui -trimpath -ldflags "-s -w" -o offcut .

test:
	go test ./...

install:
	install -Dm755 offcut $(BIN)/offcut
	install -Dm644 frontend/public/favicon.svg $(ICONS)/offcut.svg
	mkdir -p $(APPS)
	printf '[Desktop Entry]\nType=Application\nName=Offcut\nComment=Edit video together with an AI agent\nExec=$(BIN)/offcut\nIcon=offcut\nCategories=AudioVideo;Video;\n' > $(APPS)/offcut.desktop

.PHONY: all ui build headless test install
