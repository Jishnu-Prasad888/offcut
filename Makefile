BIN ?= $(HOME)/.local/bin
APPS ?= $(HOME)/.local/share/applications
ICONS ?= $(HOME)/.local/share/icons/hicolor/scalable/apps

all: ui build

ui:
	cd frontend && npm install && npm run build

build:
	go build -trimpath -ldflags "-s -w" -o offcut .

# No GTK needed: the same editor, opened in your browser.
headless: ui
	CGO_ENABLED=0 go build -tags nogui -trimpath -ldflags "-s -w" -o offcut .

# One file per system that runs without installing anything else. For trying out;
# only the Linux one has been tested.
portable: ui
	for t in linux/amd64 linux/arm64 windows/amd64 darwin/arm64 darwin/amd64; do \
		CGO_ENABLED=0 GOOS=$${t%/*} GOARCH=$${t#*/} go build -tags nogui -trimpath -ldflags "-s -w" \
			-o build/offcut-$${t%/*}-$${t#*/}$$( [ $${t%/*} = windows ] && echo .exe ) . || exit 1; \
	done

test:
	go test ./...

install:
	install -Dm755 offcut $(BIN)/offcut
	install -Dm644 frontend/public/favicon.svg $(ICONS)/offcut.svg
	mkdir -p $(APPS)
	printf '[Desktop Entry]\nType=Application\nName=Offcut\nComment=Edit video together with an AI agent\nExec=$(BIN)/offcut\nIcon=offcut\nCategories=AudioVideo;Video;\n' > $(APPS)/offcut.desktop

.PHONY: all ui build headless portable test install
